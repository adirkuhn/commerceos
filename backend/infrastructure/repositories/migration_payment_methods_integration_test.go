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

// The payment methods migration moves each account set for a code to the
// channels whose orders used that code -- both, for a code used at the
// till and in the webshop -- and an unused code by its name. The old table
// stays as it was, so the previous release still runs after a rollback.
func TestMigrationPaymentMethods_Integration(t *testing.T) {
	const before, version = 20261216170000, 20261216180000
	db, dsn := newIntegrationDBAndDSN(t)
	tid, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	var card, cash, stripe string
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		bank := repositories.NewBankingRepo(db)
		card = bankAccount(t, ctx, bank, tid, banking.AccountInput{Name: "Card", Kind: banking.KindPaymentProvider, Provider: banking.ProviderRevolut, Currency: "EUR", Active: true}).ID
		cash = bankAccount(t, ctx, bank, tid, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true}).ID
		stripe = bankAccount(t, ctx, bank, tid, banking.AccountInput{Name: "Stripe", Kind: banking.KindPaymentProvider, Provider: banking.ProviderStripe, Currency: "EUR", Active: true}).ID
		seedPaidOrder(t, ctx, db, warehouseID, "pos", "Card", "", at)
		seedPaidOrder(t, ctx, db, warehouseID, "woocommerce", "card", "Card", at)
		seedPaidOrder(t, ctx, db, warehouseID, "woocommerce", "card", "Card", at)
		return nil
	}))

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, before))
	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`INSERT INTO order_rule_payment_accounts (tenant_id, payment_method, account_id) VALUES (?, 'CARD', ?), (?, 'Cash', ?), (?, 'stripe_cc', ?)`,
		tid, card, tid, cash, tid, stripe)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, version))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	type row struct{ Channel, Code, AccountID string }
	var got []row
	require.NoError(t, db.Raw(`SELECT channel, code, account_id::text AS account_id FROM payment_methods WHERE tenant_id = ? ORDER BY channel, lower(code)`, tid).Scan(&got).Error)
	assert.Equal(t, []row{
		{Channel: "pos", Code: "CARD", AccountID: card},
		{Channel: "pos", Code: "Cash", AccountID: cash},
		{Channel: "woocommerce", Code: "CARD", AccountID: card},
		{Channel: "woocommerce", Code: "stripe_cc", AccountID: stripe},
	}, got, "card was used in both channels; cash and stripe_cc by no order, so by their name")

	old := func() (rows []struct{ PaymentMethod, AccountID string }) {
		require.NoError(t, db.Raw(`SELECT payment_method, account_id::text AS account_id FROM order_rule_payment_accounts WHERE tenant_id = ? ORDER BY lower(payment_method)`, tid).Scan(&rows).Error)
		return rows
	}
	kept := []struct{ PaymentMethod, AccountID string }{{"CARD", card}, {"Cash", cash}, {"stripe_cc", stripe}}
	assert.Equal(t, kept, old(), "the previous release's table is left as it was")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, before))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	assert.Equal(t, kept, old())
	var gone bool
	require.NoError(t, db.Raw(`SELECT to_regclass('payment_methods') IS NULL`).Row().Scan(&gone))
	assert.True(t, gone)

	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
