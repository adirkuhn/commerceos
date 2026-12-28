// Package incometax holds the use cases of the owners' income-tax page:
// what each partner of a VOF or eenmanszaak copies into their return for
// a financial year, and the fiscal corrections they keep on it.
package incometax

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appowners "github.com/adirkuhn/commerceos/application/owners"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Splits is a year's profit split, from the owners use cases.
type Splits interface {
	Split(ctx context.Context, yearID string) (appowners.YearSplit, error)
}

// Store keeps the partners' fiscal corrections per year.
type Store interface {
	// Corrections is year's corrections per partner id.
	Corrections(ctx context.Context, yearID string) (map[string][]incometax.Correction, error)
	// SetCorrections replaces a partner's corrections of a year.
	SetCorrections(ctx context.Context, yearID, partnerID string, cs []incometax.Correction) error
}

type Chart interface {
	List(ctx context.Context) ([]ledger.Account, error)
}

// Books are the journal's balances on days and movements in spans (the
// closing entry left out).
type Books interface {
	BalancesOn(ctx context.Context, dates []time.Time) ([][]journal.Balance, error)
	MovementsIn(ctx context.Context, spans []journal.Span) ([][]journal.Balance, error)
}

type Deps struct {
	DB     *gorm.DB
	Splits Splits
	Store  Store
	Chart  Chart
	Books  Books
	Outbox eventrecord.Enqueuer
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// PartnerTax is what one partner copies for the year.
type PartnerTax struct {
	Partner owners.Partner
	// Allocation is their share of the result by the split (zero while
	// the split has a problem).
	Allocation       owners.Allocation
	Corrections      []incometax.Correction
	CorrectionsMinor int64
	// ProfitMinor is their profit from the business (winst uit
	// onderneming) before the entrepreneur's deductions: their share and
	// their corrections.
	ProfitMinor int64
	Capital     incometax.Capital
}

// Report is a year's income-tax page.
type Report struct {
	Year         periods.Year
	Form         owners.LegalForm
	SplitProblem error
	Balance      incometax.Balance
	Results      incometax.Results
	Partners     []PartnerTax
}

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

// SetCorrections replaces a partner's fiscal corrections of a year; a
// closed year too, since the return is filled in after the close.
func (s *Service) SetCorrections(ctx context.Context, yearID, partnerID string, cs []incometax.Correction) (Report, error) {
	split, err := s.d.Splits.Split(ctx, yearID)
	if err != nil {
		return Report{}, fmt.Errorf("setCorrections: %w", err)
	}
	if !hasPartner(split.Partners, partnerID) {
		return Report{}, owners.ErrPartnerNotFound
	}
	clean, err := incometax.CheckCorrections(cs)
	if err != nil {
		return Report{}, err
	}
	var out Report
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		if err := s.d.Store.SetCorrections(ctx, split.Year.ID, partnerID, clean); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, s.d.Outbox, events.IncomeTaxCorrectionsSet, split.Year.ID, eventrecord.Data{
			"partner_id": partnerID, "corrections": len(clean), "total_minor": incometax.Total(clean),
		}); err != nil {
			return err
		}
		out, err = s.report(ctx, split)
		return err
	})
	if err != nil {
		return Report{}, fmt.Errorf("setCorrections: %w", err)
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
	return out, nil
}

func hasPartner(ps []owners.Partner, id string) bool {
	for _, p := range ps {
		if p.ID == id {
			return true
		}
	}
	return false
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
