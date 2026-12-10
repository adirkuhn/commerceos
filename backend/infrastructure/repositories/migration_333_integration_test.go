//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 333 gives every order line a kind: a free line becomes kind
// free, every other line a product; going down brings free_line back.
func TestMigration333_Integration_lineKind(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	shop, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 332))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var order string
	require.NoError(t, db.Raw(`INSERT INTO sales_orders (tenant_id, warehouse_id, status, currency_code, occurred_at)
		VALUES (?, ?, 'pending', 'EUR', now()) RETURNING id`, shop, warehouseID).Scan(&order).Error)
	exec(`INSERT INTO sales_order_line_items (tenant_id, sales_order_id, sku_id, name, quantity, free_line) VALUES
		(?, ?, ?, 'Wine', 2, false), (?, ?, NULL, 'Installation', 1, true), (?, ?, NULL, 'Unmatched', 1, false)`,
		shop, order, skuID, shop, order, shop, order)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 333))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	kinds := map[string]string{}
	var rows []struct{ Name, Kind string }
	require.NoError(t, db.Raw(`SELECT name, kind FROM sales_order_line_items WHERE sales_order_id = ?`, order).Scan(&rows).Error)
	for _, r := range rows {
		kinds[r.Name] = r.Kind
	}
	assert.Equal(t, map[string]string{"Wine": "product", "Installation": "free", "Unmatched": "product"}, kinds)
	exec(`INSERT INTO sales_order_line_items (tenant_id, sales_order_id, name, quantity, kind, total_minor_units) VALUES (?, ?, 'PostNL', 1, 'shipping', 495)`, shop, order)

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 332))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var free []string
	require.NoError(t, db.Raw(`SELECT name FROM sales_order_line_items WHERE sales_order_id = ? AND free_line ORDER BY name`, order).Scan(&free).Error)
	assert.Equal(t, []string{"Installation"}, free)
	var count int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM sales_order_line_items WHERE sales_order_id = ?`, order).Scan(&count).Error)
	assert.Equal(t, int64(3), count, "the charge line goes: shipping is on the order still")

	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
