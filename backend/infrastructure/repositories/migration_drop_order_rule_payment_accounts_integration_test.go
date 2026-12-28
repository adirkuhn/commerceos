//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Dropping order_rule_payment_accounts leaves the payment methods as they
// are. Rolled back, the table is there again as it was made, with one
// account per code: the till's when it has one, else another channel's.
func TestMigrationDropOrderRulePaymentAccounts_Integration(t *testing.T) {
	t.Parallel()
	const before, version = 20261231950000, 20261231980000
	db, dsn := newIntegrationDBAndDSN(t)
	tid, ctx := newTestTenant()
	other, otherCtx := newTestTenant()
	account := func(ctx context.Context, tenantID, name string) (id string) {
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			id = bankAccount(t, ctx, repositories.NewBankingRepo(db), tenantID, banking.AccountInput{Name: name, Kind: banking.KindCash, Currency: "EUR", Active: true}).ID
			return nil
		}))
		return id
	}
	till, web, others := account(ctx, tid, "Till"), account(ctx, tid, "Web"), account(otherCtx, other, "Till")

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	exists := func() (yes bool) {
		require.NoError(t, db.Raw(`SELECT to_regclass('order_rule_payment_accounts') IS NOT NULL`).Row().Scan(&yes))
		return yes
	}
	type method struct{ TenantID, Channel, Code, AccountID string }
	methods := func() (rows []method) {
		bypass()
		require.NoError(t, db.Raw(`SELECT tenant_id::text AS tenant_id, channel, code, COALESCE(account_id::text, '') AS account_id
			FROM payment_methods WHERE tenant_id IN (?, ?) ORDER BY tenant_id, channel, code`, tid, other).Scan(&rows).Error)
		return rows
	}

	mig := newMigrator(t, dsn)
	mig.DownTo(before)
	bypass()
	exec(`INSERT INTO payment_methods (tenant_id, channel, code, account_id) VALUES
		(?, 'bol', 'CARD', ?), (?, 'pos', 'Card', ?), (?, 'woocommerce', 'card', ?),
		(?, 'woocommerce', 'stripe_cc', ?), (?, 'woocommerce', 'bacs', NULL),
		(?, 'pos', 'voucher', NULL), (?, 'woocommerce', 'Voucher', ?),
		(?, 'pos', 'Card', ?)`,
		tid, web, tid, till, tid, web, tid, web, tid, tid, tid, web, other, others)
	saved := methods()
	require.Len(t, saved, 8)

	mig.UpTo(version)
	assert.False(t, exists())
	assert.Equal(t, saved, methods(), "the payment methods stay as they are")

	mig.DownTo(before)
	require.True(t, exists())
	assert.Equal(t, saved, methods())
	type row struct{ PaymentMethod, AccountID string }
	restored := func(tenantID string) (rows []row) {
		bypass()
		require.NoError(t, db.Raw(`SELECT payment_method, account_id::text AS account_id FROM order_rule_payment_accounts
			WHERE tenant_id = ? ORDER BY lower(payment_method)`, tenantID).Scan(&rows).Error)
		return rows
	}
	assert.Equal(t, []row{{"Card", till}, {"stripe_cc", web}, {"Voucher", web}}, restored(tid),
		"the till's account wins; a method without one gives way, or has no row")
	assert.Equal(t, []row{{"Card", others}}, restored(other))

	var forced bool
	require.NoError(t, db.Raw(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE relname = 'order_rule_payment_accounts'`).Row().Scan(&forced))
	assert.True(t, forced, "row level security")
	var indexes, policies int
	require.NoError(t, db.Raw(`SELECT count(*) FROM pg_indexes WHERE indexname IN ('order_rule_payment_accounts_method_idx', 'order_rule_payment_accounts_account_idx')`).Row().Scan(&indexes))
	assert.Equal(t, 2, indexes)
	require.NoError(t, db.Raw(`SELECT count(*) FROM pg_policies WHERE tablename = 'order_rule_payment_accounts' AND policyname = 'tenant_isolation'`).Row().Scan(&policies))
	assert.Equal(t, 1, policies)

	mig.UpTo(version)
	assert.False(t, exists(), "and dropped again")
}
