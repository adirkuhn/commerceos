//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// legacyTillInvoice is the till sale's invoice as CommerceOS made it
// before issue #116, with prices without VAT: each line's total without
// VAT as its price and the VAT worked out again, once for the rate --
// 7.97 for a 7.98 sale.
func legacyTillInvoice(t *testing.T, sale tillSale, sent bool) string {
	t.Helper()
	require.NoError(t, sale.applier.Apply(sale.ctx, sale.orderID))
	inv, err := sale.svc.FindBySalesOrder(sale.ctx, sale.orderID)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(sale.ctx, sale.db, func(ctx context.Context) error {
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		exec(`UPDATE invoices SET prices_include_tax = FALSE WHERE id = ?`, inv.ID)
		exec(`UPDATE invoice_lines SET net_minor = NULL, vat_minor = NULL, quantity_milli = 1000,
			unit_price_minor = CASE description WHEN 'Croissant' THEN 411 WHEN 'Coffee' THEN 228 ELSE 92 END WHERE invoice_id = ?`, inv.ID)
		if sent {
			exec(`INSERT INTO invoice_sends (tenant_id, invoice_id, method, sent_at) SELECT tenant_id, id, 'manual', now() FROM invoices WHERE id = ?`, inv.ID)
		}
		return nil
	}))
	got, err := sale.svc.Get(sale.ctx, inv.ID)
	require.NoError(t, err)
	require.Equal(t, int64(797), got.Totals().Gross, "the fixture: a cent short of the sale")
	return inv.ID
}

func TestOrderTotalRepair_Integration_CorrectsAnUnsentInvoiceInPlace(t *testing.T) {
	t.Parallel()
	sale := tillSaleUnderRule(t, "sales_low", true)
	id := legacyTillInvoice(t, sale, false)

	dry, err := sale.svc.OrderTotalRepair(sale.ctx)
	require.NoError(t, err)
	require.Len(t, dry.Cases, 1)
	assert.Equal(t, invoices.RepairInPlace, dry.Cases[0].Action)
	assert.Equal(t, int64(-1), dry.Cases[0].Difference())

	done, err := sale.svc.RepairOrderTotals(sale.ctx, nil)
	require.NoError(t, err)
	require.Len(t, done.Cases, 1)
	require.Empty(t, done.Cases[0].Error)
	assert.True(t, done.Cases[0].Applied)

	inv, err := sale.svc.Get(sale.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, int64(798), inv.Totals().Gross)
	assert.Equal(t, int64(67), inv.Totals().VAT, "the VAT the till charged")
	assert.Equal(t, int64(0), inv.Settlement(sale.now).Balance, "its payment pays it")

	again, err := sale.svc.OrderTotalRepair(sale.ctx)
	require.NoError(t, err)
	assert.Empty(t, again.Cases, "nothing left to repair")
}

func TestOrderTotalRepair_Integration_CreditsAndReissuesASentInvoice(t *testing.T) {
	t.Parallel()
	sale := tillSaleUnderRule(t, "sales_low", true)
	id := legacyTillInvoice(t, sale, true)

	done, err := sale.svc.RepairOrderTotals(sale.ctx, nil)
	require.NoError(t, err)
	require.Len(t, done.Cases, 1)
	c := done.Cases[0]
	require.Empty(t, c.Error)
	assert.Equal(t, invoices.RepairReissue, c.Action)

	old, err := sale.svc.Get(sale.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, int64(797), old.Totals().Gross, "a sent invoice stays as it was")
	assert.Nil(t, old.SalesOrderID)
	assert.Empty(t, old.Payments, "its payment moved")
	assert.Equal(t, int64(0), old.Settlement(sale.now).Balance, "credited in full")

	next, err := sale.svc.FindBySalesOrder(sale.ctx, sale.orderID)
	require.NoError(t, err)
	assert.Equal(t, c.NewInvoiceID, next.ID, "the order's invoice now")
	next, err = sale.svc.Get(sale.ctx, next.ID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Issued, next.Status)
	assert.Equal(t, int64(798), next.Totals().Gross)
	assert.Len(t, next.Payments, 1)
	assert.Equal(t, int64(0), next.Settlement(sale.now).Balance, "debtors 0")
	note, err := sale.svc.Get(sale.ctx, c.CreditNoteID)
	require.NoError(t, err)
	assert.Equal(t, int64(-797), note.Totals().Gross)

	again, err := sale.svc.OrderTotalRepair(sale.ctx)
	require.NoError(t, err)
	assert.Empty(t, again.Cases, "nothing left to repair")
}
