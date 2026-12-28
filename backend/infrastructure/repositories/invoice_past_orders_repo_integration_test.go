//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #326: past orders without an invoice, by date, channel and method; as
// commerceos_app so RLS keeps another shop's orders out.
func TestPastOrdersRepo_Integration(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	_, warehouseA := seedProductSKUWarehouse(t, superDB, ctxA)
	_, warehouseB := seedProductSKUWarehouse(t, superDB, ctxB)
	repo := repositories.NewPastOrdersRepo()
	day := func(d int) time.Time { return time.Date(2026, 11, d, 10, 0, 0, 0, time.UTC) }

	order := func(ctx context.Context, warehouseID, channel, method string, status omsDomain.SalesOrderStatus, at time.Time) string {
		o := omsDomain.SalesOrder{TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR", Status: status,
			PaymentMethod: method, TotalMinorUnits: 1210, OccurredAt: at, CreatedAt: at, UpdatedAt: at}
		require.NoError(t, repositories.NewSalesOrderRepo(db).Create(ctx, &o))
		require.NoError(t, tx(ctx).Exec(`INSERT INTO sales_order_origins (tenant_id, sales_order_id, origin) VALUES (?, ?, ?)
			ON CONFLICT (sales_order_id) DO UPDATE SET origin = EXCLUDED.origin`,
			tenant.IDFromContext(ctx), o.ID, channel).Error)
		return o.ID
	}
	var woo, till, invoiced string
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		woo = order(ctx, warehouseA, "woocommerce", "revolut_cc", omsDomain.SalesOrderStatusCompleted, day(5))
		till = order(ctx, warehouseA, "pos", "Card", omsDomain.SalesOrderStatusCompleted, day(30))
		order(ctx, warehouseA, "woocommerce", "revolut_cc", omsDomain.SalesOrderStatusCancelled, day(6))
		order(ctx, warehouseA, "woocommerce", "revolut_cc", omsDomain.SalesOrderStatusCompleted, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
		invoiced = order(ctx, warehouseA, "woocommerce", "revolut_cc", omsDomain.SalesOrderStatusCompleted, day(7))
		return nil
	}))
	seedOrderInvoice(t, db, ctxA, invoiced)
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		order(ctx, warehouseB, "woocommerce", "revolut_cc", omsDomain.SalesOrderStatusCompleted, day(5))
		return nil
	}))

	november := invoices.PastOrderFilter{From: day(1), To: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		got, more, err := repo.ListUninvoiced(ctx, november, 10)
		require.NoError(t, err)
		assert.False(t, more)
		require.Len(t, got, 2, "not cancelled, not invoiced, not December, not another shop's")
		assert.Equal(t, woo, got[0].SalesOrderID, "oldest first")
		assert.Equal(t, "woocommerce", got[0].Source)
		assert.Equal(t, "revolut_cc", got[0].PaymentMethod)
		assert.Equal(t, int64(1210), got[0].TotalMinorUnits)
		assert.Equal(t, till, got[1].SalesOrderID, "the whole last day")

		f := november
		f.Sources, f.PaymentMethods = []string{"pos"}, []string{"CARD"}
		got, _, err = repo.ListUninvoiced(ctx, f, 10)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, till, got[0].SalesOrderID)

		got, more, err = repo.ListUninvoiced(ctx, november, 1)
		require.NoError(t, err)
		assert.True(t, more)
		assert.Len(t, got, 1)
		return nil
	}))
}
