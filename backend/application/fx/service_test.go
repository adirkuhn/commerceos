package fx_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appfx "github.com/adirkuhn/commerceos/application/fx"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/domain/fx"
)

type fixture struct {
	rates    *memRates
	settings *memSettings
	feed     *fakeFeed
	outbox   *eventrecordtest.Outbox
	now      time.Time
	svc      *appfx.Service
}

// Thursday 2026-12-03, 10:00 UTC (11:00 in Frankfurt).
var thursdayMorning = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{rates: &memRates{}, settings: newMemSettings(), feed: &fakeFeed{}, outbox: &eventrecordtest.Outbox{}, now: thursdayMorning}
	f.svc = appfx.NewService(appfx.Deps{
		DB: mockDB(t), Rates: f.rates, Settings: f.settings, Shop: f.settings, Feed: f.feed, Outbox: f.outbox,
	}).WithClock(func() time.Time { return f.now })
	return f
}

func ecbDay(date string, perEUR map[string]int64) fx.ECBDay {
	return fx.ECBDay{Date: day(date), PerEUR: perEUR}
}

func TestSetManual_saves_against_the_shops_currency_and_records_the_change(t *testing.T) {
	f := newFixture(t)

	r, err := f.svc.SetManual(staffCtx(), "USD", day("2026-12-01"), 1_080_000)
	require.NoError(t, err)
	assert.Equal(t, "EUR", r.BaseCurrency)
	assert.Equal(t, fx.SourceManual, r.Source)
	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "fx.exchange_rate.set", e.Subject)
	assert.Equal(t, "USD", e.Payload["entity_id"])
	assert.Equal(t, map[string][2]any{"rate_micros": {nil, float64(1_080_000)}}, e.Changes())

	f.outbox.Events = nil
	_, err = f.svc.SetManual(staffCtx(), "USD", day("2026-12-01"), 1_090_000)
	require.NoError(t, err)
	e, _ = f.outbox.Only()
	assert.Equal(t, map[string][2]any{"rate_micros": {float64(1_080_000), float64(1_090_000)}}, e.Changes())
	assert.Len(t, f.rates.rows, 1, "the same day is replaced")
}

func TestSetManual_refuses_bad_input(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.SetManual(staffCtx(), "EUR", day("2026-12-01"), 1_000_000)
	assert.ErrorIs(t, err, fx.ErrBaseCurrency)
	_, err = f.svc.SetManual(staffCtx(), "US", day("2026-12-01"), 1_000_000)
	assert.ErrorIs(t, err, fx.ErrInvalidCurrencyCode)
	_, err = f.svc.SetManual(staffCtx(), "USD", day("2026-12-01"), 0)
	assert.ErrorIs(t, err, fx.ErrInvalidRate)
	assert.Empty(t, f.outbox.Events)
}

func TestDeleteManual_removes_only_the_hand_typed_rate(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.rates.Save(shopCtx(), &fx.ExchangeRate{RateDate: day("2026-12-01"), BaseCurrency: "EUR", CurrencyCode: "USD", RateMicros: 1_080_000, Source: fx.SourceECB}))

	err := f.svc.DeleteManual(staffCtx(), "USD", day("2026-12-01"))
	assert.ErrorIs(t, err, fx.ErrExchangeRateNotFound)

	_, err = f.svc.SetManual(staffCtx(), "USD", day("2026-12-01"), 1_090_000)
	require.NoError(t, err)
	f.outbox.Events = nil
	require.NoError(t, f.svc.DeleteManual(staffCtx(), "USD", day("2026-12-01")))
	require.Len(t, f.rates.rows, 1)
	assert.Equal(t, fx.SourceECB, f.rates.rows[0].Source)
	e, _ := f.outbox.Only()
	assert.Equal(t, "fx.exchange_rate.deleted", e.Subject)
	data := e.Payload["data"].(map[string]any)
	assert.Equal(t, "2026-12-01", data["rate_date"])
	assert.Equal(t, float64(1_090_000), data["rate_micros"])
}

func TestRateOn(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.SetManual(staffCtx(), "USD", day("2026-12-01"), 1_080_000)
	require.NoError(t, err)

	r, err := f.svc.RateOn(staffCtx(), "USD", day("2026-12-03"))
	require.NoError(t, err)
	assert.Equal(t, int64(1_080_000), r.RateMicros)
	assert.Equal(t, day("2026-12-01"), r.RateDate)

	_, err = f.svc.RateOn(staffCtx(), "USD", day("2026-11-30"))
	assert.ErrorIs(t, err, fx.ErrExchangeRateNotFound)

	r, err = f.svc.RateOn(staffCtx(), "EUR", day("2026-11-30"))
	require.NoError(t, err)
	assert.Equal(t, fx.Parity, r.RateMicros, "the shop's own currency is 1")
}

func TestCurrent_is_todays_rate_per_currency_on_the_shops_day(t *testing.T) {
	f := newFixture(t)
	f.now = time.Date(2026, 12, 3, 23, 30, 0, 0, time.UTC) // already the 4th in Amsterdam
	_, _ = f.svc.SetManual(staffCtx(), "USD", day("2026-12-01"), 1_080_000)
	_, _ = f.svc.SetManual(staffCtx(), "USD", day("2026-12-04"), 1_090_000)

	v, err := f.svc.Current(staffCtx())
	require.NoError(t, err)
	assert.Equal(t, "EUR", v.BaseCurrency)
	assert.Equal(t, day("2026-12-04"), v.Date)
	require.Len(t, v.Rates, 1)
	assert.Equal(t, int64(1_090_000), v.Rates[0].RateMicros)
}

func TestSettings_only_owners_and_admins_change_them(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.UpdateSettings(staffCtx(), true)
	assert.ErrorIs(t, err, fx.ErrForbidden)

	v, err := f.svc.Settings(staffCtx())
	require.NoError(t, err)
	assert.False(t, v.ECBEnabled, "off by default")
	assert.Equal(t, "EUR", v.BaseCurrency)
	assert.Nil(t, v.LastECBDate)

	v, err = f.svc.UpdateSettings(adminCtx(), true)
	require.NoError(t, err)
	assert.True(t, v.ECBEnabled)
	e, _ := f.outbox.Only()
	assert.Equal(t, "fx.settings.updated", e.Subject)
	assert.Equal(t, shopID, e.Payload["entity_id"])
	assert.Equal(t, true, e.Payload["data"].(map[string]any)["ecb_enabled"])
}

func TestFetchNow_needs_the_ECB_switched_on(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.FetchECBNow(adminCtx())
	assert.ErrorIs(t, err, fx.ErrECBOff)
	_, err = f.svc.FetchECBNow(staffCtx())
	assert.ErrorIs(t, err, fx.ErrForbidden)
}

func TestFetchNow_takes_the_last_90_days_for_a_shop_without_ECB_rates(t *testing.T) {
	f := newFixture(t)
	f.feed.days = []fx.ECBDay{
		ecbDay("2026-12-01", map[string]int64{"USD": 1_080_000, "GBP": 850_000}),
		ecbDay("2026-12-02", map[string]int64{"USD": 1_085_000, "GBP": 852_000}),
	}
	_, err := f.svc.UpdateSettings(adminCtx(), true)
	require.NoError(t, err)
	f.outbox.Events = nil

	res, err := f.svc.FetchECBNow(adminCtx())
	require.NoError(t, err)
	assert.Equal(t, 2, res.Days)
	assert.Equal(t, 1, f.feed.histCalls)
	assert.Len(t, f.rates.rows, 4)
	e, _ := f.outbox.Only()
	assert.Equal(t, "fx.ecb_rates.fetched", e.Subject)
	data := e.Payload["data"].(map[string]any)
	assert.Equal(t, "2026-12-01", data["from_date"])
	assert.Equal(t, "2026-12-02", data["to_date"])
	assert.Equal(t, float64(4), data["rates"])
}

// The scheduled run.

func enableECB(f *fixture, shop, currency string) {
	f.settings.byShop[shop] = fx.Settings{TenantID: shop, ECBEnabled: true}
	f.settings.currency[shop] = currency
}

func seedECB(t *testing.T, f *fixture, shop, base, date string) {
	t.Helper()
	ctx := tenant.AsTenant(context.Background(), shop)
	require.NoError(t, f.rates.Save(ctx, &fx.ExchangeRate{RateDate: day(date), BaseCurrency: base, CurrencyCode: "USD", RateMicros: 1_080_000, Source: fx.SourceECB}))
}

func TestRun_backfills_a_shop_without_ECB_rates_at_any_hour(t *testing.T) {
	f := newFixture(t)
	enableECB(f, shopID, "EUR")
	f.feed.days = []fx.ECBDay{ecbDay("2026-12-02", map[string]int64{"USD": 1_085_000})}

	require.NoError(t, f.svc.ECBRunner().Run(context.Background()))
	assert.Equal(t, 1, f.feed.histCalls)
	assert.Len(t, f.rates.rows, 1)
	assert.Equal(t, []string{"fx.ecb_rates.fetched"}, f.outbox.Subjects())
}

func TestRun_waits_for_the_days_rates(t *testing.T) {
	f := newFixture(t)
	enableECB(f, shopID, "EUR")
	seedECB(t, f, shopID, "EUR", "2026-12-02")

	// Thursday 11:00 in Frankfurt: Wednesday's rates are the latest out.
	require.NoError(t, f.svc.ECBRunner().Run(context.Background()))
	assert.Zero(t, f.feed.latestCalls+f.feed.histCalls)

	// Saturday: Friday's are the latest, and the shop has them.
	f.now = time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)
	seedECB(t, f, shopID, "EUR", "2026-12-04")
	require.NoError(t, f.svc.ECBRunner().Run(context.Background()))
	assert.Zero(t, f.feed.latestCalls+f.feed.histCalls)
}

func TestRun_after_16_downloads_the_daily_rates_once_for_every_shop(t *testing.T) {
	f := newFixture(t)
	const other = "22222222-2222-2222-2222-222222222222"
	enableECB(f, shopID, "EUR")
	enableECB(f, other, "USD")
	seedECB(t, f, shopID, "EUR", "2026-12-02")
	seedECB(t, f, other, "USD", "2026-12-02")
	f.feed.days = []fx.ECBDay{ecbDay("2026-12-03", map[string]int64{"USD": 1_087_600, "GBP": 853_900})}
	f.now = time.Date(2026, 12, 3, 15, 30, 0, 0, time.UTC) // 16:30 in Frankfurt

	require.NoError(t, f.svc.ECBRunner().Run(context.Background()))
	assert.Equal(t, 1, f.feed.latestCalls)
	assert.Zero(t, f.feed.histCalls)

	eur, err := f.rates.Find(tenant.AsTenant(context.Background(), shopID), "EUR", "GBP", day("2026-12-03"), fx.SourceECB)
	require.NoError(t, err)
	require.NotNil(t, eur)
	assert.Equal(t, int64(853_900), eur.RateMicros)

	// A dollar shop gets the euro through the euro's rates.
	usd, err := f.rates.Find(tenant.AsTenant(context.Background(), other), "USD", "EUR", day("2026-12-03"), fx.SourceECB)
	require.NoError(t, err)
	require.NotNil(t, usd)
	assert.Equal(t, int64(919_456), usd.RateMicros)
	assert.Equal(t, []string{"fx.ecb_rates.fetched", "fx.ecb_rates.fetched"}, f.outbox.Subjects())
}

func TestRun_a_day_without_rates_is_asked_for_once(t *testing.T) {
	f := newFixture(t)
	enableECB(f, shopID, "EUR")
	seedECB(t, f, shopID, "EUR", "2026-12-02")
	// A bank holiday: the feed still shows Wednesday.
	f.feed.days = []fx.ECBDay{ecbDay("2026-12-02", map[string]int64{"USD": 1_080_000})}
	f.now = time.Date(2026, 12, 3, 15, 30, 0, 0, time.UTC)
	runner := f.svc.ECBRunner()

	require.NoError(t, runner.Run(context.Background()))
	f.now = f.now.Add(time.Hour)
	require.NoError(t, runner.Run(context.Background()))
	f.now = time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC) // next morning
	require.NoError(t, runner.Run(context.Background()))
	assert.Equal(t, 1, f.feed.latestCalls)
	assert.Empty(t, f.outbox.Events, "nothing new, nothing recorded")
}

func TestRun_a_gap_of_more_than_a_day_takes_the_history(t *testing.T) {
	f := newFixture(t)
	enableECB(f, shopID, "EUR")
	seedECB(t, f, shopID, "EUR", "2026-11-27")
	f.feed.days = []fx.ECBDay{
		ecbDay("2026-11-27", map[string]int64{"USD": 1}),
		ecbDay("2026-11-30", map[string]int64{"USD": 1_081_000}),
		ecbDay("2026-12-01", map[string]int64{"USD": 1_082_000}),
		ecbDay("2026-12-02", map[string]int64{"USD": 1_083_000}),
	}
	require.NoError(t, f.svc.ECBRunner().Run(context.Background()))
	assert.Equal(t, 1, f.feed.histCalls)
	assert.Len(t, f.rates.rows, 4, "only the days after the shop's latest")
	assert.Equal(t, int64(1_080_000), f.rates.rows[0].RateMicros, "a day the shop has is left alone")
}

func TestRun_a_failed_download_is_recorded_once_per_day(t *testing.T) {
	f := newFixture(t)
	enableECB(f, shopID, "EUR")
	f.feed.err = fx.ErrECBUnavailable
	runner := f.svc.ECBRunner()

	require.NoError(t, runner.Run(context.Background()))
	require.NoError(t, runner.Run(context.Background()))
	assert.Equal(t, 2, f.feed.histCalls, "tried again")
	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "fx.ecb_rates.failed", e.Subject)
	assert.Equal(t, "unavailable", e.Payload["data"].(map[string]any)["reason"])
}

func TestRun_a_currency_the_ECB_does_not_publish(t *testing.T) {
	f := newFixture(t)
	enableECB(f, shopID, "XAF")
	f.feed.days = []fx.ECBDay{ecbDay("2026-12-02", map[string]int64{"USD": 1_085_000})}

	require.NoError(t, f.svc.ECBRunner().Run(context.Background()))
	assert.Empty(t, f.rates.rows)
	e, _ := f.outbox.Only()
	assert.Equal(t, "fx.ecb_rates.failed", e.Subject)
	assert.Equal(t, "base_not_published", e.Payload["data"].(map[string]any)["reason"])
}
