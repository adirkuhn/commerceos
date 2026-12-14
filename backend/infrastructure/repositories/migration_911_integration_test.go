//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Migration 911 keeps payouts made before it as paid (created_at and
// paid_on from paid_at) and gives their lines the recipient of the
// delivery; going down voids a payment still to pay.
func TestMigration911_Integration_paymentsToPay(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tid, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	var order string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		o := omsDomain.SalesOrder{TenantID: tid, WarehouseID: warehouseID, Number: "1001", CurrencyCode: "EUR",
			Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: time.Now(), CreatedAt: time.Now()}
		err := repositories.NewSalesOrderRepo(db).Create(ctx, &o)
		order = o.ID
		return err
	}))

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 910))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	id := func(q string, args ...any) (out string) {
		require.NoError(t, db.Raw(q, args...).Row().Scan(&out), q)
		return out
	}
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	courier := id(`INSERT INTO couriers (tenant_id, name, kind, currency_code, vat_rate_basis_points) VALUES (?, 'Jan', 'person', 'EUR', 0) RETURNING id`, tid)
	exec(`INSERT INTO delivery_assignments (tenant_id, sales_order_id, courier_id, delivery_date, order_number, shipping_method, shipping_method_title, recipient_name, recipient_city)
		VALUES (?, ?, ?, '2026-12-05', '1001', 'own_van', 'Own van', 'Ana', 'Utrecht')`, tid, order, courier)
	paid := id(`INSERT INTO delivery_payouts (tenant_id, courier_id, courier_name, currency_code, period_from, period_to, vat_rate_basis_points,
		subtotal_minor, vat_minor, total_minor, status, paid_at) VALUES (?, ?, 'Jan', 'EUR', '2026-12-01', '2026-12-31', 0, 500, 0, 500, 'paid', '2026-12-20T10:00:00Z') RETURNING id`, tid, courier)
	exec(`INSERT INTO delivery_payout_lines (payout_id, tenant_id, sales_order_id, order_number, delivery_date, fixed_minor, per_km_minor, amount_minor)
		VALUES (?, ?, ?, '1001', '2026-12-05', 500, 0, 500)`, paid, tid, order)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 911))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	var created, paidOn string
	require.NoError(t, db.Raw(`SELECT created_at::text, paid_on::text FROM delivery_payouts WHERE id = ?`, paid).Row().Scan(&created, &paidOn))
	assert.Contains(t, created, "2026-12-20")
	assert.Equal(t, "2026-12-20", paidOn)
	var name, city, title string
	require.NoError(t, db.Raw(`SELECT recipient_name, recipient_city, shipping_method_title FROM delivery_payout_lines WHERE payout_id = ?`, paid).Row().Scan(&name, &city, &title))
	assert.Equal(t, []string{"Ana", "Utrecht", "Own van"}, []string{name, city, title})

	open := id(`INSERT INTO delivery_payouts (tenant_id, courier_id, courier_name, currency_code, period_from, period_to, vat_rate_basis_points,
		subtotal_minor, vat_minor, total_minor, status) VALUES (?, ?, 'Jan', 'EUR', '2027-01-01', '2027-01-31', 0, 500, 0, 500, 'open') RETURNING id`, tid, courier)

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 910))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var status string
	require.NoError(t, db.Raw(`SELECT status FROM delivery_payouts WHERE id = ?`, open).Row().Scan(&status))
	assert.Equal(t, "voided", status, "a payment still to pay can't stay without a paid_at")
	require.NoError(t, db.Raw(`SELECT status FROM delivery_payouts WHERE id = ?`, paid).Row().Scan(&status))
	assert.Equal(t, "paid", status)

	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
