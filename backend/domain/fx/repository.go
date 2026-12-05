package fx

import (
	"context"
	"time"
)

// CurrentRates is what pricing reads: the rate that applies today.
type CurrentRates interface {
	// FindByCurrency is the rate against the shop's current currency that
	// applies today (UTC date), nil, nil when there is none.
	FindByCurrency(ctx context.Context, currencyCode string) (*ExchangeRate, error)
}

// ListFilter narrows a rate history.
type ListFilter struct {
	CurrencyCode string // "" for every currency
	From, To     *time.Time
	Limit        int
}

type ExchangeRateRepository interface {
	CurrentRates
	// RateOn is the latest rate against base for currency on or before
	// date, the hand-typed one first on a day with both; nil, nil when
	// there is none.
	RateOn(ctx context.Context, base, currency string, date time.Time) (*ExchangeRate, error)
	// Current is, per currency, the rate RateOn gives for date.
	Current(ctx context.Context, base string, date time.Time) ([]ExchangeRate, error)
	// List is the rate history against base, newest first.
	List(ctx context.Context, base string, f ListFilter) ([]ExchangeRate, error)
	// Find is one day's rate from one source; nil, nil when missing.
	Find(ctx context.Context, base, currency string, date time.Time, source Source) (*ExchangeRate, error)
	// Save creates or replaces r (one per base, currency, day and source).
	Save(ctx context.Context, r *ExchangeRate) error
	// SaveMany saves ECB rates in one go, replacing the same day's.
	SaveMany(ctx context.Context, rs []ExchangeRate) error
	Delete(ctx context.Context, id string) error
	// LatestDate is the newest day with a rate from source against base,
	// nil when there is none.
	LatestDate(ctx context.Context, base string, source Source) (*time.Time, error)
}

// Settings is a shop's exchange-rate set-up.
type Settings struct {
	TenantID   string
	ECBEnabled bool
	UpdatedAt  time.Time
}

// ECBShop is a shop that takes the ECB rates, with its currency.
type ECBShop struct {
	TenantID     string
	BaseCurrency string
}

type SettingsRepository interface {
	// GetSettings is the shop's set-up; off when never saved.
	GetSettings(ctx context.Context) (*Settings, error)
	SaveSettings(ctx context.Context, s *Settings) error
	// ECBShops lists every shop with the ECB rates on (across shops).
	ECBShops(ctx context.Context) ([]ECBShop, error)
}

// ECBDay is one day of the ECB's reference rates: per currency, how much
// of it 1 euro bought, in millionths.
type ECBDay struct {
	Date   time.Time
	PerEUR map[string]int64
}

// ECBFeed reads the ECB's reference rates.
type ECBFeed interface {
	// Latest is the most recent day published.
	Latest(ctx context.Context) (ECBDay, error)
	// Last90Days is every day published in the last 90 days, oldest first.
	Last90Days(ctx context.Context) ([]ECBDay, error)
}
