//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #337: an added line is recorded once, waits, is settled on a credit note,
// and is let go of when that credit note is deleted.
func TestInvoiceAddedLineRepo_RoundTrip(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceAddedLineRepo()
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		skuID, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
		orderID, lineA := seedSalesOrderWithLineItemForPackingDB(t, gdb, ctx, skuID, warehouseID)
		var lineB, invID, noteID string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO sales_order_line_items (tenant_id, sales_order_id, sku_id, name, quantity, total_minor_units)
			VALUES (?, ?, ?, 'Product C', 1, 300) RETURNING id`, tenantID, orderID, skuID).Scan(&lineB).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO invoices (tenant_id, currency, status, number, issue_date, due_date, sales_order_id)
			VALUES (?, 'EUR', 'issued', '2026-0001', '2026-12-01', '2026-12-15', ?) RETURNING id`, tenantID, orderID).Scan(&invID).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO invoices (tenant_id, currency, status, credits_invoice_id)
			VALUES (?, 'EUR', 'draft', ?) RETURNING id`, tenantID, invID).Scan(&noteID).Error)

		for _, li := range []string{lineA, lineB} {
			added, err := repo.Add(ctx, invoices.AddedLine{LineItemID: li, SalesOrderID: orderID, InvoiceID: invID})
			require.NoError(t, err)
			assert.True(t, added)
		}
		again, err := repo.Add(ctx, invoices.AddedLine{LineItemID: lineA, SalesOrderID: orderID, InvoiceID: invID})
		require.NoError(t, err)
		assert.False(t, again, "recorded once")

		waiting, err := repo.Waiting(ctx, invID)
		require.NoError(t, err)
		require.Len(t, waiting, 2)
		assert.Equal(t, invoices.AddedLineWaiting, waiting[0].State)

		require.NoError(t, repo.Settle(ctx, []string{lineA}, invoices.AddedLineCredited, &noteID))
		require.NoError(t, repo.Settle(ctx, []string{lineB}, invoices.AddedLineToInvoice, nil))
		waiting, err = repo.Waiting(ctx, invID)
		require.NoError(t, err)
		assert.Empty(t, waiting)

		released, err := repo.Release(ctx, noteID)
		require.NoError(t, err)
		require.Len(t, released, 1)
		assert.Equal(t, lineA, released[0].LineItemID)
		assert.Equal(t, invoices.AddedLineToInvoice, released[0].State)
		assert.Nil(t, released[0].CreditNoteID)
		var state string
		require.NoError(t, tx(ctx).Raw(`SELECT state FROM invoice_added_lines WHERE line_item_id = ?`, lineA).Scan(&state).Error)
		assert.Equal(t, "to_invoice", state)
		return nil
	}))
}
