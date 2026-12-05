package posting

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/posting"
)

// Rates finds the exchange rate that applies on a date (fx.ExchangeRateRepository).
type Rates interface {
	// RateOn is the latest rate against base for currency on or before
	// date; nil, nil when there is none.
	RateOn(ctx context.Context, base, currency string, date time.Time) (*fx.ExchangeRate, error)
}

// rateOn is the rate of currency on date against the shop's currency; 0
// when it is the shop's own, or there is none (posting then reports the
// document as needing an exchange rate).
func (s *Service) rateOn(ctx context.Context, shop, currency string, date time.Time) (int64, error) {
	if strings.EqualFold(shop, currency) || s.d.Rates == nil {
		return 0, nil
	}
	r, err := s.d.Rates.RateOn(ctx, shop, strings.ToUpper(currency), date)
	if err != nil || r == nil {
		return 0, err
	}
	return r.RateMicros, nil
}

// frozen is the rate a document was issued or booked at; one issued
// before rates were kept on documents posts at the rate of its date.
func (s *Service) frozen(ctx context.Context, shop, currency string, kept *int64, date time.Time) (int64, error) {
	if kept != nil {
		return *kept, nil
	}
	return s.rateOn(ctx, shop, currency, date)
}

func (s *Service) invoiceRate(ctx context.Context, shop string, inv *invoices.Invoice) (int64, error) {
	return s.frozen(ctx, shop, inv.Currency, inv.FXRateMicros, *inv.IssueDate)
}

func (s *Service) documentRate(ctx context.Context, shop string, doc *incoming.Document) (int64, error) {
	return s.frozen(ctx, shop, doc.Currency, doc.FXRateMicros, *doc.DocumentDate)
}

// paid is a payment on a document, for ordering.
type paid struct {
	id     string
	on     time.Time
	at     time.Time
	amount int64
}

// before adds up what was paid on a document before payment id: payments
// in the order they were made (date, then when they were added).
func before(ps []paid, id string) int64 {
	sort.SliceStable(ps, func(i, j int) bool {
		if !ps[i].on.Equal(ps[j].on) {
			return ps[i].on.Before(ps[j].on)
		}
		if !ps[i].at.Equal(ps[j].at) {
			return ps[i].at.Before(ps[j].at)
		}
		return ps[i].id < ps[j].id
	})
	var sum int64
	for _, p := range ps {
		if p.id == id {
			break
		}
		sum += p.amount
	}
	return sum
}

// booked is the line of plan on account: what the document put on debtors
// or creditors, in the shop's currency and its own.
func booked(plan *posting.Plan, account string) (shop, own int64) {
	if plan == nil {
		return 0, 0
	}
	for _, l := range plan.Lines {
		if l.AccountID == account {
			shop += l.AmountMinor
			own += l.ForeignAmountMinor
		}
	}
	return shop, own
}

// invoiceSettlement is how payment paymentID clears a sales invoice in
// another currency; nil in the shop's own.
func (s *Service) invoiceSettlement(ctx context.Context, acc posting.Accounts, shop string, inv *invoices.Invoice, paymentID string) (*posting.Settlement, error) {
	if strings.EqualFold(inv.Currency, shop) || inv.Status != invoices.Issued || inv.IssueDate == nil {
		return nil, nil
	}
	rate, err := s.invoiceRate(ctx, shop, inv)
	if err != nil || rate == 0 {
		return nil, err
	}
	in := invoicePlan(inv)
	in.RateMicros = rate
	plan, err := posting.ForInvoice(in, shop, acc)
	if err != nil {
		return nil, err
	}
	shopAmount, own := booked(plan, acc.Debtors)
	ps := make([]paid, 0, len(inv.Payments))
	for _, p := range inv.Payments {
		ps = append(ps, paid{p.ID, p.PaidOn, p.CreatedAt, p.AmountMinor})
	}
	return &posting.Settlement{RateMicros: rate, Gross: own, Booked: shopAmount, Before: before(ps, paymentID)}, nil
}

// documentSettlement is invoiceSettlement for an incoming document: what
// it owes is the credit on creditors, turned positive.
func (s *Service) documentSettlement(ctx context.Context, acc posting.Accounts, shop string, doc *incoming.Document, paymentID string) (*posting.Settlement, error) {
	if strings.EqualFold(doc.Currency, shop) || doc.Status != incoming.Booked || doc.DocumentDate == nil {
		return nil, nil
	}
	rate, err := s.documentRate(ctx, shop, doc)
	if err != nil || rate == 0 {
		return nil, err
	}
	self, err := s.selfAssessed(ctx)
	if err != nil {
		return nil, err
	}
	in := documentPlan(doc, self)
	in.RateMicros = rate
	plan, err := posting.ForDocument(in, shop, acc)
	if err != nil {
		return nil, err
	}
	shopAmount, own := booked(plan, acc.Creditors)
	ps := make([]paid, 0, len(doc.Payments))
	for _, p := range doc.Payments {
		ps = append(ps, paid{p.ID, p.PaidOn, p.CreatedAt, p.AmountMinor})
	}
	return &posting.Settlement{RateMicros: rate, Gross: -own, Booked: -shopAmount, Before: before(ps, paymentID)}, nil
}
