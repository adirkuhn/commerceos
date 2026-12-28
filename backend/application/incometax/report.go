package incometax

import (
	"context"
	"fmt"
	"time"

	appowners "github.com/adirkuhn/commerceos/application/owners"
	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

//events:none the income-tax page only reads the books (MovementsIn is a read); setting corrections (service.go) records its event

// IncomeTax is year id's income-tax page.
func (s *Service) IncomeTax(ctx context.Context, yearID string) (Report, error) {
	split, err := s.d.Splits.Split(ctx, yearID)
	if err != nil {
		return Report{}, fmt.Errorf("incomeTax: %w", err)
	}
	var out Report
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) (err error) {
		out, err = s.report(ctx, split)
		return err
	})
	if err != nil {
		return Report{}, fmt.Errorf("incomeTax: %w", err)
	}
	return out, nil
}

func (s *Service) report(ctx context.Context, split appowners.YearSplit) (Report, error) {
	y := split.Year
	chart, err := s.d.Chart.List(ctx)
	if err != nil {
		return Report{}, err
	}
	before := y.Start.AddDate(0, 0, -1)
	on, err := s.d.Books.BalancesOn(ctx, []time.Time{before, y.End})
	if err != nil {
		return Report{}, err
	}
	moves, err := s.d.Books.MovementsIn(ctx, []journal.Span{{From: y.Start, To: y.End}})
	if err != nil {
		return Report{}, err
	}
	corrections, err := s.d.Store.Corrections(ctx, y.ID)
	if err != nil {
		return Report{}, err
	}
	m := movements(moves[0])
	out := Report{
		Year: y, Form: split.Form, SplitProblem: split.Problem,
		Balance: incometax.NewBalance(chart, closings(on[0]), closings(on[1])),
		Results: incometax.NewResults(chart, m),
	}
	for _, p := range split.Partners {
		alloc := allocationOf(split.Allocations, p.ID)
		cs := corrections[p.ID]
		total := incometax.Total(cs)
		out.Partners = append(out.Partners, PartnerTax{
			Partner: p, Allocation: alloc, Corrections: cs, CorrectionsMinor: total, ProfitMinor: alloc.TotalMinor + total,
			Capital: incometax.NewCapital(split.CapitalAtStart[p.ID], alloc.TotalMinor, incometax.Movements{
				Capital: m[p.CapitalAccountID], Deposits: m[p.DepositsAccountID], Withdrawals: m[p.WithdrawalsAccountID],
			}),
		})
	}
	if err := s.deductions(ctx, split, &out); err != nil {
		return Report{}, err
	}
	return out, nil
}

func allocationOf(as []owners.Allocation, partnerID string) owners.Allocation {
	for _, a := range as {
		if a.PartnerID == partnerID {
			return a
		}
	}
	return owners.Allocation{PartnerID: partnerID}
}

// closings is each account's balance (debit positive).
func closings(bs []journal.Balance) map[string]int64 {
	out := map[string]int64{}
	for _, b := range bs {
		out[b.AccountID] += b.ClosingMinor()
	}
	return out
}

// movements is each account's debits less credits.
func movements(bs []journal.Balance) map[string]int64 {
	out := map[string]int64{}
	for _, b := range bs {
		out[b.AccountID] += b.DebitMinor - b.CreditMinor
	}
	return out
}
