//go:build integration

package repositories_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// What a payout covers follows the shop's payment methods (#92): an order
// counts for the provider account its method's money goes into. A method
// the shop has not set yet is still guessed from the provider, as before.
// Runs as commerceos_app so RLS applies, like production.
func TestBankingMatch_Integration_payoutOrdersFollowThePaymentMethods(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo, methods := repositories.NewBankingRepo(db), repositories.NewPaymentMethodRepo(db)
	tid, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, superDB, ctx)
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	in := func(ctx context.Context, fn func(ctx context.Context) error) {
		require.NoError(t, tenant.WithTenant(ctx, db, fn))
	}

	// order puts an order in: paid (nil: a till sale, paid when made).
	order := func(ctx context.Context, number, channel, method, status, currency string, at time.Time, paid *time.Time) {
		var id string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, warehouse_id, currency_code,
				status, date_paid, payment_method, total_minor_units, occurred_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1000, ?, now(), now()) RETURNING id`,
			tenant.IDFromContext(ctx), channel, number, number, warehouseID, currency, status, paid, method, at).Scan(&id).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO sales_order_origins (tenant_id, sales_order_id, origin) VALUES (?, ?, ?)
			ON CONFLICT (sales_order_id) DO UPDATE SET origin = EXCLUDED.origin`,
			tenant.IDFromContext(ctx), id, channel).Error)
	}
	paid := func(d time.Time) *time.Time { return &d }

	var pay, woo, other *banking.Account
	in(ctx, func(ctx context.Context) error {
		pay = bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Example Pay", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderOther, Currency: "EUR", Active: true})
		woo = bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Webshop gateway", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderWoo, Currency: "EUR", Active: true})
		other = bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Other gateway", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderOther, Currency: "EUR", Active: true})
		require.NoError(t, methods.Save(ctx, []paymentmethods.Method{
			{Channel: "pos", Code: "Card", AccountID: &pay.ID},
			{Channel: "woocommerce", Code: "stripe_cc", AccountID: &pay.ID},
			{Channel: "woocommerce", Code: "ideal", AccountID: &other.ID},
			{Channel: "woocommerce", Code: "bacs", NotPaidAtCheckout: true},
		}))

		order(ctx, "POS-1", "pos", "CARD", "completed", "EUR", day.AddDate(0, 0, -3), nil)
		order(ctx, "W-1", "woocommerce", "stripe_cc", "processing", "EUR", day.AddDate(0, 0, -6), paid(day.AddDate(0, 0, -2)))
		order(ctx, "W-2", "woocommerce", "ideal", "processing", "EUR", day.AddDate(0, 0, -2), paid(day.AddDate(0, 0, -2)))
		order(ctx, "W-3", "woocommerce", "bacs", "processing", "EUR", day.AddDate(0, 0, -2), paid(day.AddDate(0, 0, -2)))
		order(ctx, "W-4", "woocommerce", "paypal", "processing", "EUR", day.AddDate(0, 0, -2), paid(day.AddDate(0, 0, -2)))
		order(ctx, "W-5", "woocommerce", "stripe_cc", "pending", "EUR", day.AddDate(0, 0, -2), nil)
		order(ctx, "W-6", "woocommerce", "stripe_cc", "processing", "USD", day.AddDate(0, 0, -2), paid(day.AddDate(0, 0, -2)))
		order(ctx, "POS-2", "pos", "Card", "cancelled", "EUR", day.AddDate(0, 0, -1), nil)
		order(ctx, "POS-3", "pos", "Card", "completed", "EUR", day.AddDate(0, 0, 1), nil)
		return nil
	})
	in(otherCtx, func(ctx context.Context) error {
		order(ctx, "X-1", "pos", "Card", "completed", "EUR", day.AddDate(0, 0, -1), nil)
		return nil
	})

	numbers := func(a *banking.Account, from *time.Time, to time.Time) []string {
		var out []string
		in(ctx, func(ctx context.Context) error {
			orders, err := repo.ProviderOrders(ctx, *a, from, to)
			require.NoError(t, err)
			for _, o := range orders {
				out = append(out, o.Number)
			}
			return nil
		})
		return out
	}

	assert.Equal(t, []string{"POS-1", "W-1"}, numbers(pay, nil, day),
		"the till's card, paid when sold, and the webshop's card, by their paid date; not pending, cancelled, another currency or after the payout")
	assert.Equal(t, []string{"W-2"}, numbers(other, nil, day), "iDEAL goes to the other gateway")
	assert.Equal(t, []string{"W-4"}, numbers(woo, nil, day),
		"a webshop method not set yet is still the shop's gateway; set ones, and those paid later, are not")
	from := day.AddDate(0, 0, -3)
	assert.Equal(t, []string{"W-1"}, numbers(pay, &from, day), "after the previous payout's day")

	in(ctx, func(ctx context.Context) error {
		got, err := repo.ProviderOrders(ctx, *pay, nil, day)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, day.AddDate(0, 0, -3), got[0].PaidAt.UTC(), "a till sale is paid when made")
		return nil
	})
}

// A shop with 200k orders: what a week's payout covers stays quick.
func TestBankingMatch_Integration_payoutOrdersVolume(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("volume")
	}
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo, methods := repositories.NewBankingRepo(db), repositories.NewPaymentMethodRepo(db)
	tid, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, superDB, ctx)
	seedOrders(t, superDB, tid, warehouseID, volume(200_000, 800))

	var pay *banking.Account
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		pay = bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Example Pay", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderOther, Currency: "EUR", Active: true})
		return methods.Save(ctx, []paymentmethods.Method{{Channel: "pos", Code: "card", AccountID: &pay.ID},
			{Channel: "woocommerce", Code: "stripe_cc", AccountID: &pay.ID}})
	}))

	to := time.Now().UTC().Truncate(24 * time.Hour)
	from := to.AddDate(0, 0, -7)
	run := func() (int, time.Duration) {
		var n int
		start := time.Now()
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			orders, err := repo.ProviderOrders(ctx, *pay, &from, to)
			n = len(orders)
			return err
		}))
		return n, time.Since(start)
	}
	run()
	n, took := run()
	t.Logf("a week's payout: %d orders in %s", n, took)
	assert.Positive(t, n)
	assertNotSlow(t, took, 300*time.Millisecond)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var plan []string
		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		require.NoError(t, tx(ctx).Raw(`EXPLAIN SELECT so.id FROM `+repositories.ProviderOrdersFromForTest+`
			JOIN financial_accounts fa ON fa.id = @account WHERE so.tenant_id = @tenant AND `+repositories.ProviderOrdersWhereForTest+`
			AND `+repositories.ProviderPaidFromForTest+` AND `+repositories.ProviderPaidBeforeForTest,
			sql.Named("account", pay.ID), sql.Named("tenant", tid), sql.Named("from", from), sql.Named("to", to)).Scan(&plan).Error)
		t.Log("plan:\n" + strings.Join(plan, "\n"))
		assert.Contains(t, strings.Join(plan, "\n"), "sales_orders_date_paid_idx", "a range of days, not every order")
		assert.Contains(t, strings.Join(plan, "\n"), "sales_orders_tenant_occurred_idx", "till sales by their order date")
		return nil
	}))
}
