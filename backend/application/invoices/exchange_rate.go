package invoices

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// rateFinder finds the exchange rate that applies on a date
// (fx.ExchangeRateRepository), in the caller's transaction.
type rateFinder interface {
	RateOn(ctx context.Context, base, currency string, date time.Time) (*fx.ExchangeRate, error)
}

// WithRates fixes the exchange rate of an invoice in another currency
// than the shop's when it is issued. Without it such an invoice is issued
// only with a rate typed in on the draft.
func (s *Service) WithRates(r rateFinder) *Service {
	s.rates = r
	return s
}

// fixRate keeps the exchange rate inv is booked at, for an invoice dated
// on: the one typed in on the draft, a credit note's invoice's own, or
// the rate of that date (fx.ErrExchangeRateNotFound when there is none).
func (s *Service) fixRate(ctx context.Context, inv *invoices.Invoice, on time.Time) error {
	shop, err := s.shop.Get(ctx)
	if err != nil {
		return err
	}
	base := shop.Currency()
	if inv.IsCreditNote() && inv.FXRateMicros == nil {
		original, err := s.repo.Get(ctx, *inv.CreditsInvoiceID)
		if err != nil {
			return err
		}
		if original.Currency == inv.Currency && original.FXRateMicros != nil {
			rate := *original.FXRateMicros
			inv.FXRateMicros = &rate
		}
	}
	return inv.FixExchangeRate(base, func() (int64, error) {
		if s.rates == nil {
			return 0, fx.ErrExchangeRateNotFound
		}
		r, err := s.rates.RateOn(ctx, base, inv.Currency, on)
		if err != nil {
			return 0, err
		}
		if r == nil {
			return 0, fx.ErrExchangeRateNotFound
		}
		return r.RateMicros, nil
	})
}

// SetExchangeRate types in the rate a draft in another currency is issued
// at; nil goes back to the rate of its issue date.
func (s *Service) SetExchangeRate(ctx context.Context, id string, micros *int64) (*invoices.Invoice, error) {
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := inv.SetExchangeRate(micros, s.now()); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		out = *inv
		data := eventrecord.Data{"currency": inv.Currency, "typed_in": micros != nil}
		return eventrecord.Record(ctx, s.outbox, events.InvoiceExchangeRateSet, inv.ID, data)
	})
	if err != nil {
		return nil, fmt.Errorf("setInvoiceExchangeRate: %w", err)
	}
	return &out, nil
}
