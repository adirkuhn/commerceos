package owners

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// YearSplit is a financial year's profit split with what it gives each
// partner of the year's result so far (the final one once it is closed).
type YearSplit struct {
	Year     periods.Year
	Form     owners.LegalForm
	Partners []owners.Partner
	Split    owners.Split
	// Set says the split was set; a year of one partner needs none.
	Set bool
	// Problem is why the split cannot be booked as it is, or nil.
	Problem        error
	ResultMinor    int64
	CapitalAtStart map[string]int64
	Allocations    []owners.Allocation
}

// Split is year id's profit split.
func (s *Service) Split(ctx context.Context, yearID string) (YearSplit, error) {
	var out YearSplit
	err := s.run(ctx, "profitSplit", func(ctx context.Context) (err error) {
		y, err := s.year(ctx, yearID)
		if err != nil {
			return err
		}
		if out, err = s.yearSplit(ctx, y); err != nil {
			return err
		}
		ps, err := s.d.Years.ProfitAndLoss(ctx, y.Start, y.End)
		if err != nil {
			return err
		}
		out.ResultMinor = result(ps)
		if out.Problem == nil {
			out.Allocations = out.Split.Distribute(out.ResultMinor, out.CapitalAtStart)
		}
		return nil
	})
	return out, err
}

// SetSplit sets an open year's profit split.
func (s *Service) SetSplit(ctx context.Context, yearID string, shares []owners.Share) (YearSplit, error) {
	err := s.run(ctx, "setProfitSplit", func(ctx context.Context) error {
		y, err := s.year(ctx, yearID)
		if err != nil {
			return err
		}
		if y.ClosedAt != nil {
			return owners.ErrYearClosed
		}
		form, err := s.d.Store.LegalForm(ctx)
		if err != nil {
			return err
		}
		if !form.SplitsProfit() {
			return owners.ErrNoPartners
		}
		all, err := s.d.Store.Partners(ctx)
		if err != nil {
			return err
		}
		split := owners.Split{YearID: y.ID, Shares: shares}
		if err := split.Check(ids(activeIn(all, y))); err != nil {
			return err
		}
		if err := s.d.Store.SetSplit(ctx, split); err != nil {
			return err
		}
		per := eventrecord.Data{}
		for _, sh := range shares {
			per[sh.PartnerID] = sh.ShareBasisPoints
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.ProfitSplitSet, y.ID,
			eventrecord.Data{"partners": len(shares), "share_basis_points": per})
	})
	if err != nil {
		return YearSplit{}, err
	}
	return s.Split(ctx, yearID)
}

// withShares is active with the partners of split's shares added, in the
// order of all.
func withShares(all, active []owners.Partner, split owners.Split) []owners.Partner {
	in := map[string]bool{}
	for _, p := range active {
		in[p.ID] = true
	}
	for _, sh := range split.Shares {
		in[sh.PartnerID] = true
	}
	var out []owners.Partner
	for _, p := range all {
		if in[p.ID] {
			out = append(out, p)
		}
	}
	return out
}

func (s *Service) year(ctx context.Context, id string) (periods.Year, error) {
	ys, err := s.d.Years.Years(ctx)
	if err != nil {
		return periods.Year{}, err
	}
	for _, y := range ys {
		if y.ID == id {
			return y, nil
		}
	}
	return periods.Year{}, periods.ErrYearNotFound
}

// yearSplit is the year's split, its partners and their capital at the
// year's start; Problem says why it cannot be booked.
func (s *Service) yearSplit(ctx context.Context, y periods.Year) (YearSplit, error) {
	out := YearSplit{Year: y}
	var err error
	if out.Form, err = s.d.Store.LegalForm(ctx); err != nil || !out.Form.SplitsProfit() {
		return out, err
	}
	all, err := s.d.Store.Partners(ctx)
	if err != nil {
		return out, err
	}
	out.Partners = activeIn(all, y)
	if out.Split, err = s.d.Store.Split(ctx, y.ID); err != nil {
		return out, err
	}
	out.Set = len(out.Split.Shares) > 0
	if !out.Set && len(out.Partners) == 1 {
		// One partner has the whole result.
		out.Split = owners.Split{YearID: y.ID, Shares: []owners.Share{{PartnerID: out.Partners[0].ID, ShareBasisPoints: 10000}}}
	}
	if y.ClosedAt != nil && out.Set {
		// Booked already: the partners it was booked for, archived since
		// or not.
		out.Partners = withShares(all, out.Partners, out.Split)
	}
	switch {
	case y.ClosedAt != nil && out.Set:
	case len(out.Partners) == 0:
		out.Problem = owners.ErrNoPartners
	case len(out.Split.Shares) == 0:
		out.Problem = owners.ErrSplitMissing
	default:
		out.Problem = out.Split.Check(ids(out.Partners))
	}
	if out.CapitalAtStart, err = s.capital(ctx, out.Partners, y.Start.AddDate(0, 0, -1)); err != nil {
		return out, err
	}
	return out, nil
}

func activeIn(all []owners.Partner, y periods.Year) []owners.Partner {
	var out []owners.Partner
	for _, p := range all {
		if p.ActiveIn(y.Start, y.End) {
			out = append(out, p)
		}
	}
	return out
}

func ids(ps []owners.Partner) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.ID
	}
	return out
}

// result is the year's result, profit positive, from the P&L balances
// (debit positive).
func result(ps []periods.AccountBalance) int64 {
	var sum int64
	for _, b := range ps {
		sum += b.BalanceMinor
	}
	return -sum
}

// balancesOn is each account's balance on day, debit positive.
func (s *Service) balancesOn(ctx context.Context, day time.Time) (map[string]int64, error) {
	cols, err := s.d.Balances.BalancesOn(ctx, []time.Time{day})
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	if len(cols) == 0 {
		return out, nil
	}
	for _, b := range cols[0] {
		out[b.AccountID] = b.OpeningMinor + b.DebitMinor - b.CreditMinor
	}
	return out, nil
}

// capital is each partner's capital on day, credit positive.
func (s *Service) capital(ctx context.Context, ps []owners.Partner, day time.Time) (map[string]int64, error) {
	bal, err := s.balancesOn(ctx, day)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(ps))
	for _, p := range ps {
		out[p.ID] = -bal[p.CapitalAccountID]
	}
	return out, nil
}

// ClosingLines is periods.ResultDistribution: the lines closing year y
// adds to move resultMinor (on resultAccountID) to the partners' capital
// and close their private accounts into it. Run inside the closing's
// transaction (ctx carries it). Nothing for a business that keeps its
// result; the split's problem when it cannot be booked.
func (s *Service) ClosingLines(ctx context.Context, y periods.Year, resultAccountID string, resultMinor int64) ([]journal.Line, error) {
	ys, err := s.yearSplit(ctx, y)
	if err != nil || !ys.Form.SplitsProfit() {
		return nil, err
	}
	if ys.Problem != nil {
		return nil, ys.Problem
	}
	private, err := s.balancesOn(ctx, y.End)
	if err != nil {
		return nil, err
	}
	alloc := ys.Split.Distribute(resultMinor, ys.CapitalAtStart)
	return owners.ClosingLines(resultAccountID, ys.Partners, alloc, private), nil
}
