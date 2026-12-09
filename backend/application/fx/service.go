// Package fx holds the use cases of a shop's exchange rates: rates typed
// in by hand per day, the ECB reference rates when the shop switches them
// on, and the rate that applies on a date.
package fx

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// historyLimit caps a rate history: 90 days of every ECB currency.
const historyLimit = 3000

// Deps is what the service works with.
type Deps struct {
	DB       *gorm.DB
	Rates    fx.ExchangeRateRepository
	Settings fx.SettingsRepository
	// Shop reads the shop's settings: its currency and timezone.
	Shop   shopday.Settings
	Feed   fx.ECBFeed
	Outbox eventrecord.Enqueuer
}

// Service is the shop's exchange rates.
type Service struct {
	d   Deps
	now func() time.Time
}

func NewService(d Deps) *Service {
	return &Service{d: d, now: func() time.Time { return time.Now().UTC() }}
}

// WithClock sets the clock, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func admin(ctx context.Context) error {
	if !tenant.IsTenantAdmin(ctx) {
		return fx.ErrForbidden
	}
	return nil
}

// base is the shop's currency, inside a tenant transaction.
func (s *Service) base(ctx context.Context) (string, error) {
	ts, err := s.d.Shop.Get(ctx)
	if err != nil {
		return "", err
	}
	if ts == nil || ts.DefaultCurrency == "" {
		return "EUR", nil
	}
	return ts.DefaultCurrency, nil
}

// CurrentView is, per currency, the rate that applies on the shop's today.
type CurrentView struct {
	BaseCurrency string
	Date         time.Time
	Rates        []fx.ExchangeRate
}

func (s *Service) Current(ctx context.Context) (*CurrentView, error) {
	var v CurrentView
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		base, err := s.base(ctx)
		if err != nil {
			return err
		}
		today, err := shopday.Today(ctx, s.d.Shop, s.now())
		if err != nil {
			return err
		}
		rates, err := s.d.Rates.Current(ctx, base, today)
		if err != nil {
			return err
		}
		v = CurrentView{BaseCurrency: base, Date: today, Rates: rates}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("currentExchangeRates: %w", err)
	}
	return &v, nil
}

// History is the rates kept against the shop's currency, newest first;
// currency "" is every currency.
func (s *Service) History(ctx context.Context, currency string, from, to *time.Time) ([]fx.ExchangeRate, error) {
	var out []fx.ExchangeRate
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		base, err := s.base(ctx)
		if err != nil {
			return err
		}
		out, err = s.d.Rates.List(ctx, base, fx.ListFilter{CurrencyCode: currency, From: from, To: to, Limit: historyLimit})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("exchangeRateHistory: %w", err)
	}
	return out, nil
}

// RateOn is the rate for currency that applies on date: the latest on or
// before it, the hand-typed one first on a day with both. The shop's own
// currency is 1.
func (s *Service) RateOn(ctx context.Context, currency string, date time.Time) (*fx.ExchangeRate, error) {
	if !fx.ValidCurrencyCode(currency) {
		return nil, fx.ErrInvalidCurrencyCode
	}
	var out *fx.ExchangeRate
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		base, err := s.base(ctx)
		if err != nil {
			return err
		}
		if currency == base {
			out = &fx.ExchangeRate{RateDate: fx.Day(date), BaseCurrency: base, CurrencyCode: base, RateMicros: fx.Parity, Source: fx.SourceManual}
			return nil
		}
		if out, err = s.d.Rates.RateOn(ctx, base, currency, date); err != nil {
			return err
		}
		if out == nil {
			return fx.ErrExchangeRateNotFound
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("exchangeRateOn: %w", err)
	}
	return out, nil
}

// SetManual keeps a hand-typed rate for a day, replacing that day's.
func (s *Service) SetManual(ctx context.Context, currency string, date time.Time, rateMicros int64) (*fx.ExchangeRate, error) {
	var out fx.ExchangeRate
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		base, err := s.base(ctx)
		if err != nil {
			return err
		}
		r, err := fx.NewManualRate(base, currency, date, rateMicros)
		if err != nil {
			return err
		}
		previous, err := s.d.Rates.Find(ctx, base, currency, r.RateDate, fx.SourceManual)
		if err != nil {
			return err
		}
		if err := s.d.Rates.Save(ctx, &r); err != nil {
			return err
		}
		out = r
		var before *int64
		if previous != nil {
			before = &previous.RateMicros
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.ExchangeRateSet, currency,
			eventrecord.NewChanges().Set("rate_micros", before, r.RateMicros),
			eventrecord.Data{"rate_date": r.RateDate.Format(time.DateOnly), "base_currency": base})
	})
	if err != nil {
		return nil, fmt.Errorf("setExchangeRate: %w", err)
	}
	return &out, nil
}

// DeleteManual removes a day's hand-typed rate; an ECB rate stays.
func (s *Service) DeleteManual(ctx context.Context, currency string, date time.Time) error {
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		base, err := s.base(ctx)
		if err != nil {
			return err
		}
		r, err := s.d.Rates.Find(ctx, base, currency, fx.Day(date), fx.SourceManual)
		if err != nil {
			return err
		}
		if r == nil {
			return fx.ErrExchangeRateNotFound
		}
		if err := s.d.Rates.Delete(ctx, r.ID); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.ExchangeRateDeleted, currency, eventrecord.Data{
			"rate_date": r.RateDate.Format(time.DateOnly), "base_currency": base, "rate_micros": r.RateMicros,
		})
	})
	if err != nil {
		return fmt.Errorf("deleteExchangeRate: %w", err)
	}
	return nil
}

// SettingsView is the shop's set-up, with the newest ECB day it has.
type SettingsView struct {
	ECBEnabled   bool
	BaseCurrency string
	LastECBDate  *time.Time
}

func (s *Service) view(ctx context.Context, st *fx.Settings) (*SettingsView, error) {
	base, err := s.base(ctx)
	if err != nil {
		return nil, err
	}
	last, err := s.d.Rates.LatestDate(ctx, base, fx.SourceECB)
	if err != nil {
		return nil, err
	}
	return &SettingsView{ECBEnabled: st.ECBEnabled, BaseCurrency: base, LastECBDate: last}, nil
}

func (s *Service) Settings(ctx context.Context) (*SettingsView, error) {
	var v *SettingsView
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		st, err := s.d.Settings.GetSettings(ctx)
		if err != nil {
			return err
		}
		v, err = s.view(ctx, st)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("exchangeRateSettings: %w", err)
	}
	return v, nil
}

// UpdateSettings switches the ECB rates on or off (owners and admins).
func (s *Service) UpdateSettings(ctx context.Context, ecbEnabled bool) (*SettingsView, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var v *SettingsView
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		st, err := s.d.Settings.GetSettings(ctx)
		if err != nil {
			return err
		}
		st.ECBEnabled = ecbEnabled
		st.UpdatedAt = s.now()
		if err := s.d.Settings.SaveSettings(ctx, st); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, s.d.Outbox, events.FXSettingsUpdated, tenant.IDFromContext(ctx),
			eventrecord.Data{"ecb_enabled": ecbEnabled}); err != nil {
			return err
		}
		v, err = s.view(ctx, st)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("updateExchangeRateSettings: %w", err)
	}
	return v, nil
}

// FetchResult is what one fetch saved.
type FetchResult struct {
	Days   int
	Rates  int
	ToDate *time.Time
}

// FetchECBNow takes the ECB rates the shop is missing right away, without
// waiting for the hourly run (owners and admins, with the ECB rates on).
func (s *Service) FetchECBNow(ctx context.Context) (*FetchResult, error) {
	if err := admin(ctx); err != nil {
		return nil, err
	}
	var base string
	var latest *time.Time
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		st, err := s.d.Settings.GetSettings(ctx)
		if err != nil {
			return err
		}
		if !st.ECBEnabled {
			return fx.ErrECBOff
		}
		if base, err = s.base(ctx); err != nil {
			return err
		}
		latest, err = s.d.Rates.LatestDate(ctx, base, fx.SourceECB)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("fetchECBRates: %w", err)
	}
	f := &feedCache{feed: s.d.Feed}
	days, err := f.get(ctx, plan(latest, fx.ECBTodayOrBefore(s.now())))
	if err != nil {
		return nil, fmt.Errorf("fetchECBRates: %w", err)
	}
	res, err := s.save(ctx, base, days, latest)
	if err != nil {
		return nil, fmt.Errorf("fetchECBRates: %w", err)
	}
	return res, nil
}

// save keeps the days after latest as the shop's ECB rates, against its
// currency, and records what came in.
func (s *Service) save(ctx context.Context, base string, days []fx.ECBDay, latest *time.Time) (*FetchResult, error) {
	res := &FetchResult{}
	var rates []fx.ExchangeRate
	var from time.Time
	for _, d := range days {
		if latest != nil && !d.Date.After(*latest) {
			continue
		}
		cross, err := fx.CrossRates(d.PerEUR, base)
		if err != nil {
			return nil, err
		}
		for c, micros := range cross {
			if !fx.ValidCurrencyCode(c) || micros <= 0 {
				continue
			}
			rates = append(rates, fx.ExchangeRate{RateDate: fx.Day(d.Date), BaseCurrency: base, CurrencyCode: c, RateMicros: micros, Source: fx.SourceECB})
		}
		if res.Days == 0 {
			from = d.Date
		}
		res.Days++
		to := fx.Day(d.Date)
		res.ToDate = &to
	}
	res.Rates = len(rates)
	if res.Days == 0 {
		return res, nil
	}
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		if err := s.d.Rates.SaveMany(ctx, rates); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.ECBRatesFetched, tenant.IDFromContext(ctx), eventrecord.Data{
			"from_date": from.Format(time.DateOnly), "to_date": res.ToDate.Format(time.DateOnly),
			"days": res.Days, "rates": res.Rates, "base_currency": base,
		})
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

type feedKind int

const (
	feedNone feedKind = iota
	feedLatest
	feedHistory
)

// plan is which download brings a shop whose newest ECB day is latest up
// to want: none when it has it, the day's file for one day, else the last
// 90 days.
func plan(latest *time.Time, want time.Time) feedKind {
	if latest == nil {
		return feedHistory
	}
	switch n := fx.WorkingDaysAfter(*latest, want); {
	case n == 0:
		return feedNone
	case n == 1:
		return feedLatest
	default:
		return feedHistory
	}
}

// feedCache downloads each file at most once per run, for every shop.
type feedCache struct {
	feed    fx.ECBFeed
	latest  []fx.ECBDay
	history []fx.ECBDay
	errs    map[feedKind]error
}

func (f *feedCache) get(ctx context.Context, k feedKind) ([]fx.ECBDay, error) {
	if f.errs == nil {
		f.errs = map[feedKind]error{}
	}
	if err, ok := f.errs[k]; ok {
		return nil, err
	}
	switch k {
	case feedLatest:
		if f.latest == nil {
			d, err := f.feed.Latest(ctx)
			if err != nil {
				f.errs[k] = err
				return nil, err
			}
			f.latest = []fx.ECBDay{d}
		}
		return f.latest, nil
	case feedHistory:
		if f.history == nil {
			days, err := f.feed.Last90Days(ctx)
			if err != nil {
				f.errs[k] = err
				return nil, err
			}
			f.history = days
		}
		return f.history, nil
	}
	return nil, nil
}

// ECBRunner is the scheduled job that takes the ECB rates for every shop
// that switched them on.
type ECBRunner struct {
	s  *Service
	mu sync.Mutex
	// settled: shops that asked for a day and got nothing new (a bank
	// holiday), so the day is not asked for again.
	settled map[string]time.Time
	// failed: shops told of a failure for a day, so it is told once.
	failed map[string]time.Time
}

func (s *Service) ECBRunner() *ECBRunner {
	return &ECBRunner{s: s, settled: map[string]time.Time{}, failed: map[string]time.Time{}}
}

// Run downloads what the shops miss, each file once, and saves it per shop.
// One shop failing does not stop the others.
func (r *ECBRunner) Run(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.s
	want := fx.LatestECBDay(s.now())

	var shops []fx.ECBShop
	if err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), s.d.DB, func(ctx context.Context) error {
		var err error
		shops, err = s.d.Settings.ECBShops(ctx)
		return err
	}); err != nil {
		return fmt.Errorf("ecbRates: %w", err)
	}

	feed := &feedCache{feed: s.d.Feed}
	for _, shop := range shops {
		sctx := tenant.AsTenant(ctx, shop.TenantID)
		var latest *time.Time
		if err := tenant.WithTenant(sctx, s.d.DB, func(ctx context.Context) error {
			var err error
			latest, err = s.d.Rates.LatestDate(ctx, shop.BaseCurrency, fx.SourceECB)
			return err
		}); err != nil {
			log.Printf("ecb rates: tenant %s: %v", shop.TenantID, err)
			continue
		}
		kind := plan(latest, want)
		if kind == feedNone {
			continue
		}
		if kind == feedLatest && r.settled[shop.TenantID].Equal(want) {
			continue
		}
		days, err := feed.get(ctx, kind)
		if err == nil {
			var res *FetchResult
			if res, err = s.save(sctx, shop.BaseCurrency, days, latest); err == nil {
				delete(r.failed, shop.TenantID)
				if res.Days == 0 {
					r.settled[shop.TenantID] = want
				}
				continue
			}
		}
		log.Printf("ecb rates: tenant %s: %v", shop.TenantID, err)
		r.fail(sctx, shop.TenantID, want, err)
	}
	return nil
}

// fail records a shop's failure, once per day asked for.
func (r *ECBRunner) fail(ctx context.Context, tenantID string, want time.Time, cause error) {
	if r.failed[tenantID].Equal(want) {
		return
	}
	reason := "unavailable"
	switch {
	case errors.Is(cause, fx.ErrECBInvalidFeed):
		reason = "invalid_feed"
	case errors.Is(cause, fx.ErrBaseNotPublished):
		reason = "base_not_published"
	}
	err := tenant.WithTenant(ctx, r.s.d.DB, func(ctx context.Context) error {
		return eventrecord.Record(ctx, r.s.d.Outbox, events.ECBRatesFailed, tenantID, eventrecord.Data{"reason": reason})
	})
	if err != nil {
		log.Printf("ecb rates: tenant %s: record failure: %v", tenantID, err)
		return
	}
	r.failed[tenantID] = want
}
