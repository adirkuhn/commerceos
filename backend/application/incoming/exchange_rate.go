package incoming

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

// rateFinder finds the exchange rate that applies on a date
// (fx.ExchangeRateRepository), in the caller's transaction.
type rateFinder interface {
	RateOn(ctx context.Context, base, currency string, date time.Time) (*fx.ExchangeRate, error)
}

// WithRates fixes the exchange rate of a document in another currency
// than the shop's when it is booked. Without it such a document is booked
// only with a rate typed in on the draft.
func (s *Service) WithRates(r rateFinder) *Service {
	s.rates = r
	return s
}

// fixRate keeps the exchange rate d is booked at: the one typed in on the
// draft, or the rate of its date (fx.ErrExchangeRateNotFound when there is
// none).
func (s *Service) fixRate(ctx context.Context, d *incoming.Document) error {
	shop, err := s.shop.Get(ctx)
	if err != nil {
		return err
	}
	base := shop.Currency()
	return d.FixExchangeRate(base, func() (int64, error) {
		if s.rates == nil || d.DocumentDate == nil {
			return 0, fx.ErrExchangeRateNotFound
		}
		r, err := s.rates.RateOn(ctx, base, d.Currency, *d.DocumentDate)
		if err != nil {
			return 0, err
		}
		if r == nil {
			return 0, fx.ErrExchangeRateNotFound
		}
		return r.RateMicros, nil
	})
}

// SetExchangeRate types in the rate a draft in another currency is booked
// at; nil goes back to the rate of its date.
func (s *Service) SetExchangeRate(ctx context.Context, id string, micros *int64) (*incoming.Document, error) {
	return s.change(ctx, id, "setIncomingExchangeRate", func(ctx context.Context, d *incoming.Document) (events.ActionType, eventrecord.Data, error) {
		if err := d.SetExchangeRate(micros, s.now().UTC()); err != nil {
			return events.ActionType{}, nil, err
		}
		return events.IncomingDocumentExchangeRateSet, eventrecord.Data{"currency": d.Currency, "typed_in": micros != nil}, nil
	})
}
