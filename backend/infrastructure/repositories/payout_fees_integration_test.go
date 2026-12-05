//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A payout's fee is a transaction on the provider account that points at
// the payout; the payment fees role names its account.
func TestBankingRepo_Integration_payoutFee(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		none, err := repo.PaymentFeesAccount(ctx)
		require.NoError(t, err)
		assert.Empty(t, none, "no chart, no account")
		var fees string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, role) VALUES (?, '4960', 'Payment fees', 'expenses', 'payment_fees') RETURNING id`, tid).Scan(&fees).Error)
		got, err := repo.PaymentFeesAccount(ctx)
		require.NoError(t, err)
		assert.Equal(t, fees, got)

		main := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		stripe := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Stripe", Kind: banking.KindPaymentProvider, Provider: banking.ProviderStripe, Currency: "EUR", Active: true})
		payout := &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: day, AmountMinor: 9700, Source: banking.SourceManual}
		require.NoError(t, repo.CreateTransaction(ctx, payout))
		f, err := repo.PayoutFee(ctx, payout.ID)
		require.NoError(t, err)
		assert.Nil(t, f)

		fee := &banking.Transaction{TenantID: tid, AccountID: stripe.ID, BookingDate: day, AmountMinor: -300, Source: banking.SourceManual, PayoutOf: &payout.ID}
		require.NoError(t, repo.CreateTransaction(ctx, fee))
		f, err = repo.PayoutFee(ctx, payout.ID)
		require.NoError(t, err)
		require.NotNil(t, f)
		assert.Equal(t, fee.ID, f.ID)
		assert.Equal(t, payout.ID, *f.PayoutOf)

		again := &banking.Transaction{TenantID: tid, AccountID: stripe.ID, BookingDate: day, AmountMinor: -1, Source: banking.SourceManual, PayoutOf: &payout.ID}
		require.NoError(t, tx(ctx).SavePoint("dup").Error)
		assert.Error(t, repo.CreateTransaction(ctx, again), "one fee per payout")
		require.NoError(t, tx(ctx).RollbackTo("dup").Error)
		return nil
	}))
}

// Migration 312 gives charts set up before it a payment fees account: an
// RGS chart's own bank costs account when it has one, else a new one.
func TestMigration312_Integration_paymentFeesForExistingCharts(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	plain, _ := newTestTenant()
	rgs, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 311))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`INSERT INTO chart_setups (tenant_id, scheme) VALUES (?, ''), (?, 'nl-rgs-3.8')`, plain, rgs)
	exec(`INSERT INTO ledger_accounts (tenant_id, code, name, type, role) VALUES (?, '4960', 'Taken', 'expenses', ''), (?, '1300', 'Debtors', 'current_assets', 'debtors')`, plain, plain)
	var own string
	require.NoError(t, db.Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy) VALUES (?, '4210040', 'Bankkosten', 'expenses', 'WBedAdlBan') RETURNING id`, rgs).Scan(&own).Error)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 312))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	var got struct {
		ID, Code, Name, Type string
	}
	require.NoError(t, db.Raw(`SELECT id, code, name, type FROM ledger_accounts WHERE tenant_id = ? AND role = 'payment_fees'`, plain).Scan(&got).Error)
	assert.Equal(t, "4961", got.Code, "4960 was taken")
	assert.Equal(t, "Payment fees", got.Name)
	assert.Equal(t, "expenses", got.Type)
	require.NoError(t, db.Raw(`SELECT id FROM ledger_accounts WHERE tenant_id = ? AND role = 'payment_fees'`, rgs).Scan(&got.ID).Error)
	assert.Equal(t, own, got.ID, "the RGS chart's own account")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 311))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var roles int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM ledger_accounts WHERE role = 'payment_fees'`).Scan(&roles).Error)
	assert.Zero(t, roles)
	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
