//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Refunds recorded after their invoice was issued, and the credit notes
// made for them (#295, PR 3).

// seedCreditNote is a draft credit note of inv, made as CreateCreditNote
// does.
func seedCreditNote(t *testing.T, db *gorm.DB, ctx context.Context, inv invoices.Invoice) invoices.Invoice {
	t.Helper()
	note, err := inv.CreditNote()
	require.NoError(t, err)
	note.CreatedAt, note.UpdatedAt = refundDay, refundDay
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		note.TenantID = tenant.IDFromContext(ctx)
		return repositories.NewInvoiceRepo(db).Create(ctx, &note)
	}))
	return note
}

func linkCreditNote(t *testing.T, db *gorm.DB, ctx context.Context, refundID, invoiceID string, noteID *string) (bool, error) {
	t.Helper()
	var linked bool
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		linked, err = repositories.NewSalesOrderRefundRepo(db).LinkCreditNote(ctx, refundID, invoiceID, noteID)
		return err
	})
	return linked, err
}

func draftCreditNoteOf(t *testing.T, db *gorm.DB, ctx context.Context, invoiceID string) string {
	t.Helper()
	var id string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		id, err = repositories.NewSalesOrderRefundRepo(db).DraftCreditNoteOf(ctx, invoiceID)
		return err
	}))
	return id
}

func TestSalesOrderRefundCredits_Integration_LinkOnceReadOnTheNoteUnlinkOnDelete(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	inv := seedOrderInvoice(t, db, ctx, orderID)
	first, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))
	second, _ := createRefund(t, db, ctx, omsDomain.SalesOrderRefund{SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B",
		Quantity: 2, AmountMinorUnits: 1090, CurrencyCode: "EUR"})
	note := seedCreditNote(t, db, ctx, inv)
	assert.Empty(t, draftCreditNoteOf(t, db, ctx, inv.ID), "no refund links it yet")

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		locked, err := repositories.NewSalesOrderRefundRepo(db).LockByID(ctx, first.ID)
		require.NoError(t, err)
		assert.Equal(t, first.ID, locked.ID)
		_, err = repositories.NewSalesOrderRefundRepo(db).LockByID(ctx, "00000000-0000-0000-0000-000000000000")
		assert.ErrorIs(t, err, omsDomain.ErrSalesOrderRefundNotFound)
		return nil
	}))

	linked, err := linkCreditNote(t, db, ctx, first.ID, inv.ID, &note.ID)
	require.NoError(t, err)
	assert.True(t, linked)
	linked, err = linkCreditNote(t, db, ctx, first.ID, inv.ID, &note.ID)
	require.NoError(t, err)
	assert.False(t, linked, "a refund has one credit note")
	linked, err = linkCreditNote(t, db, ctx, second.ID, inv.ID, nil)
	require.NoError(t, err)
	assert.True(t, linked, "due for one")

	got := listRefunds(t, db, ctx, orderID)
	assert.Equal(t, note.ID, *got[0].CreditNoteID)
	assert.Equal(t, inv.ID, *got[0].InvoiceID)
	assert.True(t, got[0].AfterInvoiceIssued)
	assert.True(t, got[1].CreditNoteDue())
	assert.Equal(t, note.ID, draftCreditNoteOf(t, db, ctx, inv.ID))

	// The credit note names the refund it credits, and that it was paid back.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		read, err := repositories.NewInvoiceRepo(db).Get(ctx, note.ID)
		require.NoError(t, err)
		require.Len(t, read.CreditedRefunds, 1)
		r := read.CreditedRefunds[0]
		assert.Equal(t, first.ID, r.ID)
		assert.Equal(t, orderID, r.SalesOrderID)
		assert.Equal(t, int64(545), r.AmountMinor)
		assert.True(t, r.PaidBack())
		assert.Equal(t, refundDay, *r.PaidOn)
		plain, err := repositories.NewInvoiceRepo(db).Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.Empty(t, plain.CreditedRefunds, "an invoice credits nothing")

		unlinked, err := repositories.NewSalesOrderRefundRepo(db).UnlinkCreditNote(ctx, note.ID)
		require.NoError(t, err)
		require.Len(t, unlinked, 1)
		assert.Equal(t, first.ID, unlinked[0].ID)
		assert.True(t, unlinked[0].CreditNoteDue())
		return repositories.NewInvoiceRepo(db).Delete(ctx, note.ID)
	}))
	got = listRefunds(t, db, ctx, orderID)
	assert.Nil(t, got[0].CreditNoteID)
	assert.True(t, got[0].CreditNoteDue(), "open for that part again; the refund stays")
	assert.Equal(t, omsDomain.RefundStatePaid, got[0].State)
	assert.Empty(t, draftCreditNoteOf(t, db, ctx, inv.ID))

	// A credit note deleted without asking the repo is let go by the
	// database; the refund stays due.
	again := seedCreditNote(t, db, ctx, inv)
	linked, err = linkCreditNote(t, db, ctx, second.ID, inv.ID, &again.ID)
	require.NoError(t, err)
	require.True(t, linked)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewInvoiceRepo(db).Delete(ctx, again.ID)
	}))
	assert.True(t, listRefunds(t, db, ctx, orderID)[1].CreditNoteDue())
}

// The issued credit note is no draft to add to.
func TestSalesOrderRefundCredits_Integration_OnlyADraftIsAddedTo(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	inv := seedOrderInvoice(t, db, ctx, orderID)
	refund, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))
	note := seedCreditNote(t, db, ctx, inv)
	_, err := linkCreditNote(t, db, ctx, refund.ID, inv.ID, &note.ID)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		repo := repositories.NewInvoiceRepo(db)
		read, err := repo.Get(ctx, note.ID)
		if err != nil {
			return err
		}
		if err := read.Issue("C-1", refundDay); err != nil {
			return err
		}
		return repo.Update(ctx, read)
	}))
	assert.Empty(t, draftCreditNoteOf(t, db, ctx, inv.ID))
}

// A link never points to another shop's document, nor to a credit note
// of another invoice; a credit note link without "after issue" is refused
// by the database.
func TestSalesOrderRefundCredits_Integration_OnlyItsOwnInvoicesCreditNoteOfItsShop(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orderID, lineID := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	inv := seedOrderInvoice(t, db, ctx, orderID)
	refund, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))

	_, other := newTestTenant()
	otherOrder, _ := seedRefundOrder(t, db, other)
	otherInvoice := seedOrderInvoice(t, db, other, otherOrder)
	otherNote := seedCreditNote(t, db, other, otherInvoice)

	linked, err := linkCreditNote(t, db, ctx, refund.ID, otherInvoice.ID, nil)
	require.NoError(t, err)
	assert.False(t, linked, "another shop's invoice")
	linked, err = linkCreditNote(t, db, ctx, refund.ID, inv.ID, &otherNote.ID)
	require.NoError(t, err)
	assert.False(t, linked, "another shop's credit note")

	secondOrder, _ := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	secondInvoice := seedOrderInvoiceNumbered(t, db, ctx, secondOrder, "2026-0002")
	linked, err = linkCreditNote(t, db, ctx, refund.ID, secondInvoice.ID, nil)
	require.NoError(t, err)
	assert.False(t, linked, "another order's invoice")
	secondNote := seedCreditNote(t, db, ctx, secondInvoice)
	linked, err = linkCreditNote(t, db, ctx, refund.ID, inv.ID, &secondNote.ID)
	require.NoError(t, err)
	assert.False(t, linked, "a credit note of another invoice")
	got := listRefunds(t, db, ctx, orderID)[0]
	assert.Nil(t, got.InvoiceID)
	assert.Nil(t, got.CreditNoteID)
	assert.False(t, got.AfterInvoiceIssued)

	// Another shop's refunds are not found to unlink.
	var none omsDomain.SalesOrderRefunds
	require.NoError(t, tenant.WithTenant(other, db, func(ctx context.Context) error {
		var err error
		none, err = repositories.NewSalesOrderRefundRepo(db).UnlinkCreditNote(ctx, otherNote.ID)
		return err
	}))
	assert.Empty(t, none)

	note := seedCreditNote(t, db, ctx, inv)
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE sales_order_refunds SET credit_note_id = ? WHERE id = ?`, note.ID, refund.ID).Error
	})
	assert.ErrorContains(t, err, "sales_order_refunds_credit_note_after_issue_check")
}

// Merging a refund's draft credit note into another of the same invoice
// takes the refund along; the repair's page reads the refunds recorded
// after each invoice was issued.
func TestSalesOrderRefundCredits_Integration_MergeAndRepairPage(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	inv := seedOrderInvoice(t, db, ctx, orderID)
	before, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 500))
	_, err := linkInvoice(t, db, ctx, orderID, inv.ID)
	require.NoError(t, err)
	refund, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))
	drop := seedCreditNote(t, db, ctx, inv)
	keep := seedCreditNote(t, db, ctx, inv)
	_, err = linkCreditNote(t, db, ctx, refund.ID, inv.ID, &drop.ID)
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		_, err := repositories.NewInvoiceRepo(db).Merge(ctx, keep.ID, drop.ID)
		return err
	}))
	got := listRefunds(t, db, ctx, orderID)
	assert.Nil(t, got[0].CreditNoteID, "recorded before: not the credit note's")
	assert.Equal(t, keep.ID, *got[1].CreditNoteID)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		page, err := repositories.NewInvoiceRepo(db).OrderInvoices(ctx, "", 50)
		require.NoError(t, err)
		require.Len(t, page, 1)
		require.Len(t, page[0].RefundsAfterIssue, 1)
		assert.Equal(t, refund.ID, page[0].RefundsAfterIssue[0].ID)
		assert.NotEqual(t, before.ID, page[0].RefundsAfterIssue[0].ID)
		return nil
	}))
}

// The issue's path end to end (#295): the order rule issued and settled
// the invoice; an item refunded in packing afterwards gets one draft
// credit note of only that item, also when replayed. Paid back, the
// payment is on the invoice and the credit note shows the refund paid.
func TestOrderRule_Integration_ARefundAfterIssueGetsOneDraftCreditNote(t *testing.T) {
	t.Parallel()
	sale := tillSaleUnderRule(t, "sales_low", true)
	require.NoError(t, sale.applier.Apply(sale.ctx, sale.orderID))
	inv, err := sale.svc.FindBySalesOrder(sale.ctx, sale.orderID)
	require.NoError(t, err)
	require.Equal(t, invoices.Issued, inv.Status)
	require.Equal(t, int64(798), inv.Totals().Gross)

	refunds := repositories.NewSalesOrderRefundRepo(sale.db)
	var refund omsDomain.SalesOrderRefund
	require.NoError(t, tenant.WithTenant(sale.ctx, sale.db, func(ctx context.Context) error {
		var lineID string
		if err := tx(ctx).Raw(`UPDATE sales_order_line_items SET refunded_quantity = 1, refunded_amount_minor_units = 249
			WHERE sales_order_id = ? AND name = 'Coffee' RETURNING id`, sale.orderID).Scan(&lineID).Error; err != nil {
			return err
		}
		change := "11111111-1111-1111-1111-111111111111"
		refund = omsDomain.SalesOrderRefund{TenantID: tenant.IDFromContext(ctx), SalesOrderID: sale.orderID, LineItemID: &lineID,
			ItemName: "Coffee", Quantity: 1, AmountMinorUnits: 249, CurrencyCode: "EUR", SourceChangeID: &change}
		_, err := refunds.Create(ctx, &refund)
		return err
	}))

	require.NoError(t, sale.svc.RefundChanged(sale.ctx, refund.ID))
	require.NoError(t, sale.svc.RefundChanged(sale.ctx, refund.ID), "a replay")

	got := listRefunds(t, sale.db, sale.ctx, sale.orderID)
	require.Len(t, got, 1)
	require.NotNil(t, got[0].CreditNoteID)
	assert.Equal(t, inv.ID, *got[0].InvoiceID)
	note, err := sale.svc.Get(sale.ctx, *got[0].CreditNoteID)
	require.NoError(t, err)
	assert.Equal(t, invoices.Draft, note.Status)
	assert.Equal(t, inv.ID, *note.CreditsInvoiceID)
	assert.Equal(t, int64(-249), note.Totals().Gross)
	require.Len(t, note.Lines, 1)
	require.Len(t, note.CreditedRefunds, 1)
	assert.False(t, note.CreditedRefunds[0].PaidBack())
	var count int64
	require.NoError(t, tenant.WithTenant(sale.ctx, sale.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT count(*) FROM invoices WHERE credits_invoice_id = ?`, inv.ID).Scan(&count).Error
	}))
	assert.Equal(t, int64(1), count, "one credit note")
	same, err := sale.svc.Get(sale.ctx, inv.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(798), same.Totals().Gross, "the issued invoice never changes")

	require.NoError(t, tenant.WithTenant(sale.ctx, sale.db, func(ctx context.Context) error {
		r, err := refunds.FindForUpdate(ctx, sale.orderID, refund.ID)
		if err != nil {
			return err
		}
		r.MarkPaid(omsDomain.RefundPayment{PaidOn: sale.now})
		return refunds.SavePayment(ctx, *r)
	}))
	require.NoError(t, sale.svc.RefundChanged(sale.ctx, refund.ID))

	paid, err := sale.svc.Get(sale.ctx, inv.ID)
	require.NoError(t, err)
	require.Len(t, paid.Payments, 2)
	assert.Equal(t, int64(-249), paid.Payments[1].AmountMinor, "on the invoice, not the credit note")
	note, err = sale.svc.Get(sale.ctx, note.ID)
	require.NoError(t, err)
	require.Len(t, note.CreditedRefunds, 1)
	assert.True(t, note.CreditedRefunds[0].PaidBack())
	assert.Equal(t, paid.Payments[1].ID, *note.CreditedRefunds[0].InvoicePaymentID)
	assert.Empty(t, note.Payments)

	_, err = sale.svc.IssueByHand(sale.ctx, note.ID)
	require.NoError(t, err)
	paid, err = sale.svc.Get(sale.ctx, inv.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(0), paid.Settlement(sale.now).Balance)

	// Made by hand once more: refused, it is credited.
	_, err = sale.svc.MakeRefundCreditNote(sale.ctx, refund.ID)
	assert.ErrorIs(t, err, omsDomain.ErrRefundCredited)
}
