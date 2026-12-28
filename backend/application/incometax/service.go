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
	// Settings and Assets give the partners' deductions.
	Settings Settings
	Assets   Assets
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
	Facts       incometax.Facts
	Deductions  incometax.Deductions
}

// Report is a year's income-tax page.
type Report struct {
	Year         periods.Year
	Form         owners.LegalForm
	SplitProblem error
	Balance      incometax.Balance
	Results      incometax.Results
	Partners     []PartnerTax
	// Params are the year's tax figures, from ParamsSource.
	Params       incometax.Params
	ParamsSource ParamsSource
	KIA          incometax.Investments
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

func hasPartner(ps []owners.Partner, id string) bool {
	for _, p := range ps {
		if p.ID == id {
			return true
		}
	}
	return false
}
