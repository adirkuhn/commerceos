//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The order total repair reads only the invoices made here from an order:
// not one recorded from elsewhere, a credit note or one the bookkeeping
// import brought in.
func TestInvoiceRepo_OrderInvoicesForTheRepair(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(gdb), tenantID)
		order := func(number string, total int64) string {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, warehouse_id, currency_code,
				total_minor_units, occurred_at, created_at, updated_at) VALUES (?, 'woocommerce', ?, ?, ?, 'EUR', ?, now(), now(), now()) RETURNING id`,
				tenantID, number, number, warehouseID, total).Scan(&id).Error)
			return id
		}
		day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
		invoice := func(number, orderID string, external bool, credits *string) *invoices.Invoice {
			inv := &invoices.Invoice{TenantID: tenantID, Status: invoices.Issued, Number: number, SalesOrderID: &orderID, External: external,
				CreditsInvoiceID: credits, Currency: "EUR", Language: "en", BillTo: invoices.BillTo{Name: "Example Shop B.V."},
				IssueDate: &day, DueDate: &day, CreatedAt: day, UpdatedAt: day,
				Lines: []invoices.Line{{Description: "Product A", QuantityMilli: 1000, UnitPriceMinor: 1000, VATCodeID: &vatID, VATRateBasisPoints: 900}}}
			require.NoError(t, repo.Create(ctx, inv))
			return inv
		}
		made := invoice("2026-0001", order("1001", 1090), false, nil)
		invoice("EXT-1", order("1002", 1090), true, nil)
		imported := invoice("2026-0003", order("1003", 1090), false, nil)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id)
			VALUES (?, 'adm', 'sales_invoice', 's-1', ?)`, tenantID, imported.ID).Error)
		note := invoice("2026-0004", order("1004", -1090), false, &made.ID)
		pay := invoices.Payment{InvoiceID: made.ID, PaidOn: day, AmountMinor: 1090}
		require.NoError(t, repo.AddPayment(ctx, &pay))

		got, err := repo.OrderInvoices(ctx, "", 10)
		require.NoError(t, err)
		require.Len(t, got, 1, "not external, imported or a credit note")
		assert.Equal(t, made.ID, got[0].Invoice.ID)
		assert.Equal(t, "1001", got[0].OrderNumber)
		assert.Equal(t, "EUR", got[0].OrderCurrency)
		assert.Equal(t, int64(1090), got[0].OrderTotalMinor)
		assert.Len(t, got[0].Invoice.Lines, 1)
		assert.Len(t, got[0].Invoice.Payments, 1)
		assert.Len(t, got[0].Invoice.CreditNotes, 1, "its credit note shows")
		after, err := repo.OrderInvoices(ctx, made.ID, 10)
		require.NoError(t, err)
		assert.Empty(t, after, "paged after it")

		next := invoice("2026-0005", order("1005", 1090), false, nil)
		moved, err := repo.MovePayments(ctx, made.ID, next.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, moved)
		n, err := repo.Get(ctx, next.ID)
		require.NoError(t, err)
		assert.Len(t, n.Payments, 1)

		require.NoError(t, repo.UnlinkOrder(ctx, made.ID))
		m, err := repo.Get(ctx, made.ID)
		require.NoError(t, err)
		assert.Nil(t, m.SalesOrderID)
		assert.Empty(t, m.Payments)
		_ = note
		return nil
	}))
}
