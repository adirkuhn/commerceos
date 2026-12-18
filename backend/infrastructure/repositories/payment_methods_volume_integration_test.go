//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/setup"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// seedOrders puts n orders of a shop straight into the tables, over the
// two years before now, paid by one of eight methods on two channels.
func seedOrders(t *testing.T, db *gorm.DB, tid, warehouseID string, n int) {
	t.Helper()
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec(`SET LOCAL session_replication_role = replica`).Error)
		require.NoError(t, tx.Exec(`INSERT INTO sales_orders (tenant_id, source, external_order_id, warehouse_id, currency_code, total_minor_units,
				occurred_at, payment_method, payment_method_title, status)
			SELECT ?, CASE WHEN g % 2 = 0 THEN 'woocommerce' ELSE 'pos' END, 'vol-' || g, ?, 'EUR', 1000 + g % 5000,
				now() - (g % 730) * interval '1 day' - (g % 1440) * interval '1 minute',
				(ARRAY['stripe_cc', 'bacs', 'ideal', 'Card', 'cash', 'voucher', 'paypal', 'cod'])[1 + g % 8], 'Method', 'completed'
			FROM generate_series(1, ?) g`, tid, warehouseID, n).Error)
		return tx.Exec(`INSERT INTO sales_order_origins (tenant_id, sales_order_id, origin)
			SELECT tenant_id, id, source FROM sales_orders WHERE tenant_id = ?`, tid).Error
	}))
	require.NoError(t, db.Exec(`ANALYZE sales_orders`).Error)
	require.NoError(t, db.Exec(`ANALYZE sales_order_origins`).Error)
}

// A shop with 200k orders: a method's count and last orders, and the
// set-up checklist's methods used lately, stay quick (#92).
func TestPaymentMethods_Integration_volume(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("volume")
	}
	gdb, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	tid, base := newTestTenant()
	ctx := tenant.WithRole(base, tenant.RoleCustomerOwner)
	_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
	seedOrders(t, gdb, tid, warehouseID, volume(200_000, 800))
	otherID, otherCtx := newTestTenant()
	_, otherWarehouse := seedProductSKUWarehouse(t, gdb, otherCtx)
	seedOrders(t, gdb, otherID, otherWarehouse, volume(50_000, 200))

	repo := repositories.NewPaymentMethodRepo(app)
	timed := func(name string, limit time.Duration, fn func(ctx context.Context) error) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, app, fn)) // warm
		start := time.Now()
		require.NoError(t, tenant.WithTenant(ctx, app, fn))
		took := time.Since(start)
		t.Logf("%s: %s", name, took)
		assertNotSlow(t, took, limit, name)
	}

	timed("Recent", 100*time.Millisecond, func(ctx context.Context) error {
		r, err := repo.Recent(ctx, "pos", "card", 3)
		assert.Len(t, r, 3)
		return err
	})
	// The worst case: none of the method's 25k orders is of the channel, so
	// each is looked at. The pages only ask for methods with orders there.
	timed("Recent, a method of the other channel", 800*time.Millisecond, func(ctx context.Context) error {
		r, err := repo.Recent(ctx, "pos", "stripe_cc", 3)
		assert.Empty(t, r, "the webshop's")
		return err
	})
	require.NoError(t, tenant.WithTenant(ctx, app, func(ctx context.Context) error {
		require.NoError(t, repositories.NewModuleRepo(app).SetChoice(ctx, settings.ModuleInvoices, true, time.Now()))
		return repo.Save(ctx, []paymentmethods.Method{{Channel: "woocommerce", Code: "stripe_cc", NotPaidAtCheckout: true}})
	}))
	svc := setupService(app, &eventrecordtest.Outbox{})
	timed("setup checklist", 300*time.Millisecond, func(ctx context.Context) error {
		c, err := svc.Get(ctx)
		assert.Equal(t, setup.Attention, stepStatus(c, setup.StepPaymentMethods))
		return err
	})

	// The plans: index ranges, not every order of the shop.
	require.NoError(t, tenant.WithTenant(ctx, app, func(ctx context.Context) error {
		var plan []string
		require.NoError(t, tx(ctx).Exec(`SET LOCAL enable_seqscan = off`).Error)
		require.NoError(t, tx(ctx).Raw(`EXPLAIN SELECT so.id FROM sales_orders so
			JOIN sales_order_origins o ON o.tenant_id = so.tenant_id AND o.sales_order_id = so.id
			WHERE so.tenant_id = ? AND lower(so.payment_method) = lower(btrim(?)) AND o.origin = ?
			ORDER BY lower(so.payment_method), so.occurred_at DESC, so.id DESC LIMIT 3`, tid, "card", "pos").Scan(&plan).Error)
		t.Log("Recent:\n" + strings.Join(plan, "\n"))
		assert.Contains(t, strings.Join(plan, "\n"), "sales_orders_payment_method_idx")
		return nil
	}))
}
