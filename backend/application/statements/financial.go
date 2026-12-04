package statements

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/statements"
)

//events:none the financial reports only read the books

// ErrUnknownPartySide: a party report is of customers or suppliers.
var ErrUnknownPartySide = errs.New("REPORT_UNKNOWN_PARTY_SIDE", "the report lists customers or suppliers")

// FinancialReports reads what the cash flow, party and VAT reports need
// beyond the journal (repositories.FinancialReportsRepo).
type FinancialReports interface {
	VATMovements(ctx context.Context, from, to time.Time) ([]statements.VATMovement, error)
	CustomerNames(ctx context.Context, ids []string) (map[string]string, error)
	SupplierNames(ctx context.Context, ids []string) (map[string]string, error)
}

func checkRange(r statements.Range) error {
	if r.From.After(r.To) {
		return ErrRangeInvalid
	}
	return nil
}

// CashFlow is the money of the cash and bank accounts over r, by where it
// came from and went to. Each account opens with its balance the day
// before r and closes with its balance at r's end.
func (s *Service) CashFlow(ctx context.Context, r statements.Range) (statements.CashFlow, error) {
	var out statements.CashFlow
	if err := checkRange(r); err != nil {
		return out, err
	}
	err := s.run(ctx, "cashFlow", func(ctx context.Context) error {
		accounts, err := s.d.Chart.List(ctx)
		if err != nil {
			return err
		}
		before := r.From.AddDate(0, 0, -1)
		opening, err := s.d.Journal.TrialBalance(ctx, nil, &before, nil)
		if err != nil {
			return err
		}
		entries, err := s.d.Journal.Between(ctx, r.From, r.To)
		if err != nil {
			return err
		}
		out = statements.NewCashFlow(r, accounts, opening, entries)
		return nil
	})
	return out, err
}

// Trend is revenue and costs per account over r's months or quarters,
// next to the same months a year before when compare is set.
func (s *Service) Trend(ctx context.Context, r statements.Range, g statements.Grain, compare bool) (statements.Trend, error) {
	var out statements.Trend
	buckets, err := statements.SplitRange(r, g)
	if err != nil {
		return out, err
	}
	var cmp []statements.Range
	if compare {
		cmp = statements.YearEarlier(buckets)
	}
	err = s.run(ctx, "trend", func(ctx context.Context) error {
		accounts, h, err := s.chart(ctx)
		if err != nil {
			return err
		}
		all := append(append([]statements.Range(nil), buckets...), cmp...)
		cols := make([][]journal.Balance, len(all))
		for i, x := range all {
			if cols[i], err = s.d.Journal.Movements(ctx, x.From, x.To); err != nil {
				return err
			}
		}
		out = statements.NewTrend(g, buckets, cmp, accounts, h, cols...)
		return nil
	})
	return out, err
}

// Parties is the revenue per customer or the costs per supplier over r,
// with the documents they came from, largest first.
func (s *Service) Parties(ctx context.Context, side statements.PartySide, r statements.Range) (statements.PartyReport, error) {
	var out statements.PartyReport
	if side != statements.CustomerRevenue && side != statements.SupplierCosts {
		return out, ErrUnknownPartySide
	}
	if err := checkRange(r); err != nil {
		return out, err
	}
	err := s.run(ctx, "parties", func(ctx context.Context) error {
		accounts, err := s.d.Chart.List(ctx)
		if err != nil {
			return err
		}
		entries, err := s.d.Journal.Between(ctx, r.From, r.To)
		if err != nil {
			return err
		}
		out = statements.NewPartyReport(side, r, accounts, entries)
		ids := make([]string, len(out.Parties))
		for i, p := range out.Parties {
			ids[i] = p.PartyID
		}
		var names map[string]string
		if side == statements.CustomerRevenue {
			names, err = s.d.Reports.CustomerNames(ctx, ids)
		} else {
			names, err = s.d.Reports.SupplierNames(ctx, ids)
		}
		if err != nil {
			return err
		}
		out.Named(names)
		return nil
	})
	return out, err
}

// VATByCode is each VAT code's turnover or costs, VAT owed and VAT to
// reclaim over r, every entry counted by its own date.
func (s *Service) VATByCode(ctx context.Context, r statements.Range) (statements.VATByCode, error) {
	var out statements.VATByCode
	if err := checkRange(r); err != nil {
		return out, err
	}
	err := s.run(ctx, "vatByCode", func(ctx context.Context) error {
		codes, err := s.d.Codes.List(ctx)
		if err != nil {
			return err
		}
		moves, err := s.d.Reports.VATMovements(ctx, r.From, r.To)
		if err != nil {
			return err
		}
		out = statements.NewVATByCode(r, codes, moves)
		return nil
	})
	return out, err
}
