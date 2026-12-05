//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func fxDay(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

// fxAsAdmin runs q past RLS, in a transaction of its own.
func fxAsAdmin(t *testing.T, gdb *gorm.DB, q string, args ...any) {
	t.Helper()
	require.NoError(t, gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT set_config('app.current_tenant', 'bypass_rls', true)`).Error; err != nil {
			return err
		}
		return tx.Exec(q, args...).Error
	}))
}

func fxRate(base, ccy, date string, micros int64, src fx.Source) *fx.ExchangeRate {
	return &fx.ExchangeRate{RateDate: fxDay(date), BaseCurrency: base, CurrencyCode: ccy, RateMicros: micros, Source: src}
}

func TestExchangeRateRepo_Integration_RateOn(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewExchangeRateRepo(gdb)
	tid, ctx := newTestTenant()
	_, otherCtx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, repo.Save(ctx, fxRate("EUR", "USD", "2026-12-01", 1_080_000, fx.SourceECB)))
		require.NoError(t, repo.Save(ctx, fxRate("EUR", "USD", "2026-12-03", 1_085_100, fx.SourceECB)))
		require.NoError(t, repo.Save(ctx, fxRate("EUR", "USD", "2026-12-03", 1_090_000, fx.SourceManual)))
		require.NoError(t, repo.Save(ctx, fxRate("EUR", "USD", "2026-12-04", 1_087_600, fx.SourceECB)))
		require.NoError(t, repo.Save(ctx, fxRate("USD", "GBP", "2026-12-04", 790_000, fx.SourceManual)))

		// Before any rate: none.
		got, err := repo.RateOn(ctx, "EUR", "USD", fxDay("2026-11-30"))
		require.NoError(t, err)
		assert.Nil(t, got)

		// A day without a rate takes the one before.
		got, err = repo.RateOn(ctx, "EUR", "USD", fxDay("2026-12-02"))
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, int64(1_080_000), got.RateMicros)

		// On a day with both, the hand-typed one counts.
		got, err = repo.RateOn(ctx, "EUR", "USD", fxDay("2026-12-03"))
		require.NoError(t, err)
		assert.Equal(t, fx.SourceManual, got.Source)
		assert.Equal(t, int64(1_090_000), got.RateMicros)
		assert.Equal(t, tid, got.TenantID)

		// A later day wins over an older hand-typed one.
		got, err = repo.RateOn(ctx, "EUR", "USD", fxDay("2026-12-10"))
		require.NoError(t, err)
		assert.Equal(t, fx.SourceECB, got.Source)
		assert.Equal(t, fxDay("2026-12-04"), got.RateDate)

		// Another base is another set of rates.
		got, err = repo.RateOn(ctx, "EUR", "GBP", fxDay("2026-12-10"))
		require.NoError(t, err)
		assert.Nil(t, got)

		current, err := repo.Current(ctx, "EUR", fxDay("2026-12-03"))
		require.NoError(t, err)
		require.Len(t, current, 1)
		assert.Equal(t, int64(1_090_000), current[0].RateMicros)

		hist, err := repo.List(ctx, "EUR", fx.ListFilter{CurrencyCode: "USD", Limit: 10})
		require.NoError(t, err)
		require.Len(t, hist, 4)
		assert.Equal(t, fxDay("2026-12-04"), hist[0].RateDate, "newest first")

		from := fxDay("2026-12-02")
		hist, err = repo.List(ctx, "EUR", fx.ListFilter{From: &from, Limit: 10})
		require.NoError(t, err)
		assert.Len(t, hist, 3)

		latest, err := repo.LatestDate(ctx, "EUR", fx.SourceECB)
		require.NoError(t, err)
		require.NotNil(t, latest)
		assert.Equal(t, fxDay("2026-12-04"), *latest)
		none, err := repo.LatestDate(ctx, "GBP", fx.SourceECB)
		require.NoError(t, err)
		assert.Nil(t, none)
		return nil
	}))

	// Another shop sees none of it.
	require.NoError(t, tenant.WithTenant(otherCtx, gdb, func(ctx context.Context) error {
		hist, err := repo.List(ctx, "EUR", fx.ListFilter{Limit: 10})
		require.NoError(t, err)
		assert.Empty(t, hist)
		return nil
	}))
}

func TestExchangeRateRepo_Integration_SaveReplacesAndDeletes(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewExchangeRateRepo(gdb)
	_, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		r := fxRate("EUR", "USD", "2026-12-04", 1_080_000, fx.SourceManual)
		require.NoError(t, repo.Save(ctx, r))
		first := r.ID
		r2 := fxRate("EUR", "USD", "2026-12-04", 1_090_000, fx.SourceManual)
		require.NoError(t, repo.Save(ctx, r2))
		assert.Equal(t, first, r2.ID, "the same day and source is replaced")

		got, err := repo.Find(ctx, "EUR", "USD", fxDay("2026-12-04"), fx.SourceManual)
		require.NoError(t, err)
		assert.Equal(t, int64(1_090_000), got.RateMicros)

		require.NoError(t, repo.SaveMany(ctx, []fx.ExchangeRate{
			*fxRate("EUR", "USD", "2026-12-04", 1_087_600, fx.SourceECB),
			*fxRate("EUR", "GBP", "2026-12-04", 853_900, fx.SourceECB),
		}))
		require.NoError(t, repo.SaveMany(ctx, []fx.ExchangeRate{*fxRate("EUR", "USD", "2026-12-04", 1_087_700, fx.SourceECB)}))
		ecb, err := repo.Find(ctx, "EUR", "USD", fxDay("2026-12-04"), fx.SourceECB)
		require.NoError(t, err)
		assert.Equal(t, int64(1_087_700), ecb.RateMicros)

		require.NoError(t, repo.Delete(ctx, first))
		got, err = repo.Find(ctx, "EUR", "USD", fxDay("2026-12-04"), fx.SourceManual)
		require.NoError(t, err)
		assert.Nil(t, got)
		return nil
	}))
}

// Pricing reads today's rate against the shop's current currency.
func TestExchangeRateRepo_Integration_FindByCurrency(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewExchangeRateRepo(gdb)
	tid, ctx := newTestTenant()
	today := fx.Day(time.Now().UTC())

	fxAsAdmin(t, gdb, `INSERT INTO tenant_settings (tenant_id, default_currency) VALUES (?, 'EUR')`, tid)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, repo.Save(ctx, &fx.ExchangeRate{RateDate: today.AddDate(0, 0, -3), BaseCurrency: "EUR", CurrencyCode: "USD", RateMicros: 1_080_000, Source: fx.SourceManual}))
		require.NoError(t, repo.Save(ctx, &fx.ExchangeRate{RateDate: today.AddDate(0, 0, 1), BaseCurrency: "EUR", CurrencyCode: "USD", RateMicros: 1_200_000, Source: fx.SourceManual}))
		require.NoError(t, repo.Save(ctx, &fx.ExchangeRate{RateDate: today, BaseCurrency: "GBP", CurrencyCode: "USD", RateMicros: 1_300_000, Source: fx.SourceManual}))

		got, err := repo.FindByCurrency(ctx, "USD")
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, int64(1_080_000), got.RateMicros, "not tomorrow's, not another base's")

		none, err := repo.FindByCurrency(ctx, "JPY")
		require.NoError(t, err)
		assert.Nil(t, none)
		return nil
	}))
}

func TestFXSettingsRepo_Integration(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewFXSettingsRepo()
	tid, ctx := newTestTenant()
	other, otherCtx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.False(t, s.ECBEnabled, "off by default")
		s.ECBEnabled = true
		require.NoError(t, repo.SaveSettings(ctx, s))
		got, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.True(t, got.ECBEnabled)
		return nil
	}))
	fxAsAdmin(t, gdb, `INSERT INTO tenant_settings (tenant_id, default_currency) VALUES (?, 'USD'), (?, 'EUR')`, tid, other)
	require.NoError(t, tenant.WithTenant(otherCtx, gdb, func(ctx context.Context) error {
		return repo.SaveSettings(ctx, &fx.Settings{TenantID: other, ECBEnabled: false})
	}))

	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), gdb, func(ctx context.Context) error {
		shops, err := repo.ECBShops(ctx)
		require.NoError(t, err)
		require.Len(t, shops, 1)
		assert.Equal(t, fx.ECBShop{TenantID: tid, BaseCurrency: "USD"}, shops[0])
		return nil
	}))
}

// Migration 310 turns every undated rate into a hand-typed rate from the
// day it was last changed, against the shop's currency.
func TestMigration310_Integration_ratesByDay(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	shop, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 309))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	bypass()
	exec(`INSERT INTO tenant_settings (tenant_id, default_currency) VALUES (?, 'EUR')`, shop)
	exec(`INSERT INTO fx_rates (tenant_id, currency_code, rate_basis_points, updated_at) VALUES (?, 'USD', 10876, '2026-11-20T10:00:00Z')`, shop)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 310))
	bypass()

	var got []struct {
		RateDate     time.Time
		BaseCurrency string
		CurrencyCode string
		RateMicros   int64
		Source       string
	}
	require.NoError(t, db.Raw(`SELECT rate_date, base_currency, currency_code, rate_micros, source FROM exchange_rates_daily WHERE tenant_id = ?`, shop).Scan(&got).Error)
	require.Len(t, got, 1)
	assert.Equal(t, "2026-11-20", got[0].RateDate.Format("2006-01-02"))
	assert.Equal(t, "EUR", got[0].BaseCurrency)
	assert.Equal(t, "USD", got[0].CurrencyCode)
	assert.Equal(t, int64(1_087_600), got[0].RateMicros)
	assert.Equal(t, "manual", got[0].Source)

	// And back.
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 309))
	bypass()
	var bp int64
	require.NoError(t, db.Raw(`SELECT rate_basis_points FROM fx_rates WHERE tenant_id = ? AND currency_code = 'USD'`, shop).Scan(&bp).Error)
	assert.Equal(t, int64(10876), bp)
}
