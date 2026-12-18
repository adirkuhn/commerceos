//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An order's shipping and fees are lines of their own kind: the default
// listing stays goods only (stock, picking, packing and the channels see
// no change), the full listing puts the charges after the goods, and a
// page of orders reads its charge totals in one query.
func TestSalesOrderLineItemRepo_Integration_chargeLines(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orders := repositories.NewSalesOrderRepo(db)
	lines := repositories.NewSalesOrderLineItemRepo(db)

	var withCharges, without string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		for _, id := range []*string{&withCharges, &without} {
			o := omsDomain.SalesOrder{TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, Status: omsDomain.SalesOrderStatusPending,
				CurrencyCode: "EUR", OccurredAt: now, CreatedAt: now, UpdatedAt: now}
			if err := orders.Create(ctx, &o); err != nil {
				return err
			}
			*id = o.ID
		}
		make := func(order string, l omsDomain.SalesOrderLineItem, at time.Time) error {
			l.TenantID, l.SalesOrderID, l.Quantity, l.CreatedAt = tenant.IDFromContext(ctx), order, 1, at
			return lines.Create(ctx, &l)
		}
		// The shipping line is made first: the full listing still puts it
		// after the goods.
		for i, l := range []omsDomain.SalesOrderLineItem{
			{Kind: omsDomain.LineKindShipping, Name: "PostNL", TotalMinorUnits: 375},
			{Kind: omsDomain.LineKindProduct, SKUID: &skuID, Name: "Wine", TotalMinorUnits: 1000},
			{Kind: omsDomain.LineKindFree, Name: "Installation", TotalMinorUnits: 500},
			{Kind: omsDomain.LineKindShipping, Name: "PostNL", TotalMinorUnits: 120},
			{Kind: omsDomain.LineKindFee, Name: "Packaging", TotalMinorUnits: 150},
			{Kind: omsDomain.LineKindFee, Name: "Coupon", TotalMinorUnits: -300},
		} {
			if err := make(withCharges, l, now.Add(time.Duration(i)*time.Second)); err != nil {
				return err
			}
		}
		return make(without, omsDomain.SalesOrderLineItem{SKUID: &skuID, Name: "Wine", TotalMinorUnits: 1000}, now)
	}))

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		goods, err := lines.ListBySalesOrder(ctx, withCharges)
		require.NoError(t, err)
		assert.Equal(t, []string{"Wine", "Installation"}, names(goods))
		assert.Equal(t, omsDomain.LineKindFree, goods[1].Kind)

		all, err := lines.ListAllBySalesOrder(ctx, withCharges)
		require.NoError(t, err)
		assert.Equal(t, []string{"Wine", "Installation", "PostNL", "PostNL", "Packaging", "Coupon"}, names(all))

		totals, err := lines.ChargeTotalsBySalesOrders(ctx, []string{withCharges, without})
		require.NoError(t, err)
		assert.Equal(t, map[string]omsDomain.ChargeTotals{withCharges: {ShippingMinorUnits: 495, FeeLabel: "Coupon, Packaging", FeeMinorUnits: -150}}, totals)
		return nil
	}))
}

// A product line names its SKU; no other kind may, and a charge is one.
func TestSalesOrderLineItemRepo_Integration_chargeConstraints(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orders := repositories.NewSalesOrderRepo(db)
	lines := repositories.NewSalesOrderLineItemRepo(db)
	for _, bad := range []omsDomain.SalesOrderLineItem{
		{Kind: omsDomain.LineKindShipping, SKUID: &skuID, Quantity: 1},
		{Kind: omsDomain.LineKindFree, SKUID: &skuID, Quantity: 1},
		{Kind: omsDomain.LineKindFee, Quantity: 2},
	} {
		err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			now := time.Now()
			o := omsDomain.SalesOrder{TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, Status: omsDomain.SalesOrderStatusPending,
				CurrencyCode: "EUR", OccurredAt: now, CreatedAt: now, UpdatedAt: now}
			if err := orders.Create(ctx, &o); err != nil {
				return err
			}
			bad.TenantID, bad.SalesOrderID, bad.CreatedAt = tenant.IDFromContext(ctx), o.ID, now
			return lines.Create(ctx, &bad)
		})
		assert.Error(t, err, "%+v", bad)
	}
}

// A page of orders reads its charge totals from the partial charges
// index, fast among a large table of other shops' lines. Run as the app
// role, so RLS scopes the read as in production.
func TestSalesOrderLineItemRepo_Integration_chargeTotalsFastAtVolume(t *testing.T) {
	t.Parallel()
	super, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	tid, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, super, ctx)
	require.NoError(t, super.Exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`).Error)
	// 2000 shops of 100 orders (at volume), each with two goods lines and
	// a shipping line: 600k lines.
	require.NoError(t, super.Exec(`INSERT INTO sales_orders (id, tenant_id, warehouse_id, status, currency_code, occurred_at)
		SELECT gen_random_uuid(), t, ?, 'completed', 'EUR', now()
		FROM (SELECT gen_random_uuid() t FROM generate_series(1, ?)) shops CROSS JOIN generate_series(1, 100)`, warehouseID, volume(2000, 3)).Error)
	require.NoError(t, super.Exec(`INSERT INTO sales_order_line_items (tenant_id, sales_order_id, name, quantity, kind, total_minor_units)
		SELECT o.tenant_id, o.id, k.name, 1, k.kind, 100 FROM sales_orders o
		CROSS JOIN (VALUES ('A', 'product'), ('B', 'free'), ('PostNL', 'shipping')) k(name, kind)`).Error)
	var ids []string
	require.NoError(t, super.Exec(`INSERT INTO sales_orders (id, tenant_id, warehouse_id, status, currency_code, occurred_at)
		SELECT gen_random_uuid(), ?, ?, 'completed', 'EUR', now() FROM generate_series(1, 50)`, tid, warehouseID).Error)
	require.NoError(t, super.Raw(`SELECT id FROM sales_orders WHERE tenant_id = ?`, tid).Scan(&ids).Error)
	require.NoError(t, super.Exec(`INSERT INTO sales_order_line_items (tenant_id, sales_order_id, name, quantity, kind, total_minor_units)
		SELECT tenant_id, id, 'PostNL', 1, 'shipping', 495 FROM sales_orders WHERE tenant_id = ?`, tid).Error)
	require.NoError(t, super.Exec(`ANALYZE sales_order_line_items; ANALYZE sales_orders`).Error)

	plan := explainNoSeqScan(t, super, `SELECT sales_order_id, kind, SUM(total_minor_units) FROM sales_order_line_items
		WHERE tenant_id = ? AND sales_order_id IN ? AND kind IN ('shipping', 'fee') GROUP BY sales_order_id, kind`, tid, ids)
	t.Logf("plan:\n%s", plan)
	assert.NotContains(t, plan, "Seq Scan on sales_order_line_items", "reads by index")

	lines := repositories.NewSalesOrderLineItemRepo(db)
	start := time.Now()
	for range volume(200, 2) {
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			totals, err := lines.ChargeTotalsBySalesOrders(ctx, ids)
			require.NoError(t, err)
			require.Len(t, totals, 50)
			return nil
		}))
	}
	took := time.Since(start)
	t.Logf("pages of 50 orders' charge totals: %s", took)
	assertNotSlow(t, took, 5*time.Second)
}

func names(lines []omsDomain.SalesOrderLineItem) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.Name
	}
	return out
}

func joinLines(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}
