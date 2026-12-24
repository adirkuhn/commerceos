//go:build integration

package repositories_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var refundDay = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

// seedOrderInvoice is an issued invoice of the order.
func seedOrderInvoice(t *testing.T, db *gorm.DB, ctx context.Context, orderID string) invoices.Invoice {
	t.Helper()
	return seedOrderInvoiceNumbered(t, db, ctx, orderID, "2026-0001")
}

// seedOrderInvoiceNumbered is seedOrderInvoice issued as number (a shop's
// second invoice).
func seedOrderInvoiceNumbered(t *testing.T, db *gorm.DB, ctx context.Context, orderID, number string) invoices.Invoice {
	t.Helper()
	var out invoices.Invoice
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tenantID := tenant.IDFromContext(ctx)
		vatID := seedVATCode(t, ctx, *repositories.NewVATCodeRepo(db), tenantID)
		inv := &invoices.Invoice{
			TenantID: tenantID, Status: invoices.Draft, SalesOrderID: &orderID, Currency: "EUR", Language: "en", PaymentTermDays: 14,
			BillTo:    invoices.BillTo{Name: "Jan Voorbeeld"},
			Lines:     []invoices.Line{{Description: "Product B", QuantityMilli: 2000, UnitPriceMinor: 500, VATCodeID: &vatID, VATRateBasisPoints: 2100}},
			CreatedAt: refundDay, UpdatedAt: refundDay,
		}
		repo := repositories.NewInvoiceRepo(db)
		if err := repo.Create(ctx, inv); err != nil {
			return err
		}
		if err := inv.Issue(number, refundDay); err != nil {
			return err
		}
		out = *inv
		return repo.Update(ctx, inv)
	}))
	return out
}

func addInvoicePayment(t *testing.T, db *gorm.DB, ctx context.Context, inv invoices.Invoice, amount int64) string {
	t.Helper()
	var id string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		p, err := inv.NewPayment(refundDay, amount, "", refundDay)
		if err != nil {
			return err
		}
		if err := repositories.NewInvoiceRepo(db).AddPayment(ctx, &p); err != nil {
			return err
		}
		id = p.ID
		return nil
	}))
	return id
}

func linkPayment(t *testing.T, db *gorm.DB, ctx context.Context, refundID, paymentID string) (bool, error) {
	t.Helper()
	var linked bool
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		linked, err = repositories.NewSalesOrderRefundRepo(db).LinkPayment(ctx, refundID, paymentID)
		return err
	})
	return linked, err
}

func linkInvoice(t *testing.T, db *gorm.DB, ctx context.Context, orderID, invoiceID string) ([]string, error) {
	t.Helper()
	var ids []string
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		ids, err = repositories.NewSalesOrderRefundRepo(db).LinkInvoice(ctx, orderID, invoiceID)
		return err
	})
	return ids, err
}

func paidRefund(orderID, lineID string, amount int64) omsDomain.SalesOrderRefund {
	day := refundDay
	return omsDomain.SalesOrderRefund{SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1,
		AmountMinorUnits: amount, CurrencyCode: "EUR", State: omsDomain.RefundStatePaid, PaidOn: &day}
}

func TestSalesOrderRefundLinks_Integration_InvoiceThenOnePaymentEach(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	first, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))
	second, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))
	inv := seedOrderInvoice(t, db, ctx, orderID)

	ids, err := linkInvoice(t, db, ctx, orderID, inv.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{first.ID, second.ID}, ids)
	ids, err = linkInvoice(t, db, ctx, orderID, inv.ID)
	require.NoError(t, err)
	assert.Empty(t, ids, "linked once")

	received := addInvoicePayment(t, db, ctx, inv, 1090)
	payA := addInvoicePayment(t, db, ctx, inv, -545)
	payB := addInvoicePayment(t, db, ctx, inv, -545)

	linked, err := linkPayment(t, db, ctx, first.ID, payA)
	require.NoError(t, err)
	assert.True(t, linked)
	linked, err = linkPayment(t, db, ctx, first.ID, payB)
	require.NoError(t, err)
	assert.False(t, linked, "a refund has one payment")
	_, err = linkPayment(t, db, ctx, second.ID, payA)
	assert.ErrorIs(t, err, omsDomain.ErrRefundPaymentLinked, "an equal amount still needs its own payment")
	linked, err = linkPayment(t, db, ctx, second.ID, payB)
	require.NoError(t, err)
	assert.True(t, linked)

	got := listRefunds(t, db, ctx, orderID)
	require.Len(t, got, 2)
	assert.Equal(t, inv.ID, *got[0].InvoiceID)
	assert.Equal(t, payA, *got[0].InvoicePaymentID)
	assert.Equal(t, payB, *got[1].InvoicePaymentID)

	// The invoice names the refund each negative payment records.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		read, err := repositories.NewInvoiceRepo(db).Get(ctx, inv.ID)
		require.NoError(t, err)
		byID := map[string]invoices.Payment{}
		for _, p := range read.Payments {
			byID[p.ID] = p
		}
		assert.Nil(t, byID[received].Refund)
		require.NotNil(t, byID[payA].Refund)
		assert.Equal(t, invoices.PaymentRefund{ID: first.ID, SalesOrderID: orderID, ItemName: "Product B", Quantity: 1}, *byID[payA].Refund)
		assert.Equal(t, second.ID, byID[payB].Refund.ID)

		// Removing the payment unlinks it; the refund stays, paid.
		unlinked, err := repositories.NewSalesOrderRefundRepo(db).UnlinkPayment(ctx, payA)
		require.NoError(t, err)
		assert.Equal(t, first.ID, unlinked)
		require.NoError(t, repositories.NewInvoiceRepo(db).DeletePayment(ctx, inv.ID, payA))
		none, err := repositories.NewSalesOrderRefundRepo(db).UnlinkPayment(ctx, payA)
		require.NoError(t, err)
		assert.Empty(t, none)
		return nil
	}))
	got = listRefunds(t, db, ctx, orderID)
	assert.Nil(t, got[0].InvoicePaymentID)
	assert.Equal(t, omsDomain.RefundStatePaid, got[0].State)

	// A deleted payment the repo was not asked to unlink is let go by the
	// database.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewInvoiceRepo(db).DeletePayment(ctx, inv.ID, payB)
	}))
	assert.Nil(t, listRefunds(t, db, ctx, orderID)[1].InvoicePaymentID)
}

func TestSalesOrderRefundLinks_Integration_OnlyThatInvoicesPaymentOfThatShop(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	refund, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))

	linked, err := linkPayment(t, db, ctx, refund.ID, addInvoicePayment(t, db, ctx, seedOrderInvoice(t, db, ctx, orderID), -545))
	require.NoError(t, err)
	assert.False(t, linked, "the refund names no invoice yet")

	_, other := newTestTenant()
	otherOrder, _ := seedRefundOrder(t, db, other)
	otherInvoice := seedOrderInvoice(t, db, other, otherOrder)
	otherPayment := addInvoicePayment(t, db, other, otherInvoice, -545)

	_, err = linkInvoice(t, db, ctx, orderID, otherInvoice.ID)
	assert.Error(t, err, "another shop's invoice is refused")

	inv, err := func() (invoices.Invoice, error) {
		var out *invoices.Invoice
		err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			out, err = repositories.NewInvoiceRepo(db).FindBySalesOrder(ctx, orderID)
			return err
		})
		return *out, err
	}()
	require.NoError(t, err)
	_, err = linkInvoice(t, db, ctx, orderID, inv.ID)
	require.NoError(t, err)
	linked, err = linkPayment(t, db, ctx, refund.ID, otherPayment)
	require.NoError(t, err)
	assert.False(t, linked, "another shop's payment is not one of its invoice")
	assert.Nil(t, listRefunds(t, db, ctx, orderID)[0].InvoicePaymentID)
}

// Merging invoices, or the repair's reissue, takes the refunds along.
func TestSalesOrderRefundLinks_Integration_RefundsFollowTheirPayments(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))
	inv := seedOrderInvoice(t, db, ctx, orderID)
	_, err := linkInvoice(t, db, ctx, orderID, inv.ID)
	require.NoError(t, err)

	var next string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		repo := repositories.NewInvoiceRepo(db)
		other := &invoices.Invoice{TenantID: tenant.IDFromContext(ctx), Status: invoices.Draft, Currency: "EUR", Language: "en",
			BillTo: invoices.BillTo{Name: "Jan"}, CreatedAt: refundDay, UpdatedAt: refundDay}
		if err := repo.Create(ctx, other); err != nil {
			return err
		}
		next = other.ID
		_, err := repo.MovePayments(ctx, inv.ID, next)
		return err
	}))
	assert.Equal(t, next, *listRefunds(t, db, ctx, orderID)[0].InvoiceID)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		_, err := repositories.NewInvoiceRepo(db).Merge(ctx, inv.ID, next)
		return err
	}))
	assert.Equal(t, inv.ID, *listRefunds(t, db, ctx, orderID)[0].InvoiceID)
}

func TestInvoiceRepo_Integration_RefundReviewFlags(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, _ := seedRefundOrder(t, db, ctx)
	inv := seedOrderInvoice(t, db, ctx, orderID)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		repo := repositories.NewInvoiceRepo(db)
		got, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.False(t, got.LinesEdited)
		assert.False(t, got.RefundReview)
		got.LinesEdited, got.RefundReview = true, true
		require.NoError(t, repo.Update(ctx, got))
		again, err := repo.Get(ctx, inv.ID)
		require.NoError(t, err)
		assert.True(t, again.LinesEdited)
		assert.True(t, again.RefundReview)
		return nil
	}))
}

// The rollout migration: a flagged order's refunded lines that an older
// release left without refund rows get an open one for what is not
// covered; run twice it adds nothing.
func TestSalesOrderRefundsRolloutMigration_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orderID, lineID := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	coveredOrder, coveredLine := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	unflagged, unflaggedLine := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		for _, line := range []string{lineID, coveredLine, unflaggedLine} {
			if err := tx(ctx).Exec(`UPDATE sales_order_line_items SET refunded_quantity = 2, refunded_amount_minor_units = 1000 WHERE id = ?`, line).Error; err != nil {
				return err
			}
		}
		return tx(ctx).Exec(`UPDATE sales_orders SET needs_manual_refund_review = true WHERE id IN ?`, []string{orderID, coveredOrder}).Error
	}))
	createRefund(t, db, ctx, omsDomain.SalesOrderRefund{SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1,
		AmountMinorUnits: 500, CurrencyCode: "EUR"})
	createRefund(t, db, ctx, omsDomain.SalesOrderRefund{SalesOrderID: coveredOrder, LineItemID: &coveredLine, ItemName: "Product B", Quantity: 2,
		AmountMinorUnits: 1000, CurrencyCode: "EUR"})

	raw, err := os.ReadFile("../db/migrations/20261224140100_sales_order_refunds_rollout.sql")
	require.NoError(t, err)
	up, _, _ := strings.Cut(strings.SplitN(string(raw), "-- +goose Up", 2)[1], "-- +goose Down")
	migrate := func() { require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(up).Error })) }
	migrate()
	migrate()

	got := listRefunds(t, db, ctx, orderID)
	require.Len(t, got, 2, "the part the older release did not record")
	assert.Equal(t, int64(1), got[1].Quantity)
	assert.Equal(t, int64(500), got[1].AmountMinorUnits)
	assert.Equal(t, omsDomain.RefundStateOpen, got[1].State)
	assert.Equal(t, "USD", got[1].CurrencyCode, "the order's currency")
	assert.Len(t, listRefunds(t, db, ctx, coveredOrder), 1, "covered already")
	assert.Empty(t, listRefunds(t, db, ctx, unflagged), "not flagged for a manual refund")
}

// A negative payment recorded twice, merged: the refund it records is
// recorded by the payment kept.
func TestSalesOrderRefundLinks_Integration_MergedPaymentKeepsTheRefund(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	refund, _ := createRefund(t, db, ctx, paidRefund(orderID, lineID, 545))
	inv := seedOrderInvoice(t, db, ctx, orderID)
	_, err := linkInvoice(t, db, ctx, orderID, inv.ID)
	require.NoError(t, err)
	recorded := addInvoicePayment(t, db, ctx, inv, -545)
	imported := addInvoicePayment(t, db, ctx, inv, -545)
	linked, err := linkPayment(t, db, ctx, refund.ID, recorded)
	require.NoError(t, err)
	require.True(t, linked)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewPaymentDedupeRepo(db).Remove(ctx, paydedupe.OnInvoice, imported, recorded)
	}))

	assert.Equal(t, imported, *listRefunds(t, db, ctx, orderID)[0].InvoicePaymentID)
}

// The order rule's path end to end (#295): an item refunded before the
// rule issues and settles the invoice is left out of it; the sale's whole
// payment is recorded, the refund is due, and once paid back it is a
// negative payment linked to the refund: balance 0, also when replayed.
func TestOrderRule_Integration_ARefundedSaleIsInvoicedNetAndPaidBack(t *testing.T) {
	t.Parallel()
	sale := tillSaleUnderRule(t, "sales_low", true)
	refunds := repositories.NewSalesOrderRefundRepo(sale.db)
	var refund omsDomain.SalesOrderRefund
	require.NoError(t, tenant.WithTenant(sale.ctx, sale.db, func(ctx context.Context) error {
		var lineID string
		if err := tx(ctx).Raw(`UPDATE sales_order_line_items SET refunded_quantity = 1, refunded_amount_minor_units = 249
			WHERE sales_order_id = ? AND name = 'Coffee' RETURNING id`, sale.orderID).Scan(&lineID).Error; err != nil {
			return err
		}
		refund = omsDomain.SalesOrderRefund{TenantID: tenant.IDFromContext(ctx), SalesOrderID: sale.orderID, LineItemID: &lineID,
			ItemName: "Coffee", Quantity: 1, AmountMinorUnits: 249, CurrencyCode: "EUR"}
		_, err := refunds.Create(ctx, &refund)
		return err
	}))

	require.NoError(t, sale.applier.Apply(sale.ctx, sale.orderID))

	inv, err := sale.svc.FindBySalesOrder(sale.ctx, sale.orderID)
	require.NoError(t, err)
	require.Equal(t, invoices.Issued, inv.Status)
	assert.Equal(t, int64(798-249), inv.Totals().Gross)
	require.Len(t, inv.Payments, 1)
	assert.Equal(t, int64(798), inv.Payments[0].AmountMinor, "what the customer paid")
	assert.Equal(t, invoices.StateRefundDue, inv.Settlement(sale.now).State)

	require.NoError(t, tenant.WithTenant(sale.ctx, sale.db, func(ctx context.Context) error {
		r, err := refunds.FindForUpdate(ctx, sale.orderID, refund.ID)
		if err != nil {
			return err
		}
		r.MarkPaid(omsDomain.RefundPayment{PaidOn: sale.now})
		return refunds.SavePayment(ctx, *r)
	}))
	require.NoError(t, sale.svc.RefundChanged(sale.ctx, refund.ID))
	require.NoError(t, sale.svc.RefundChanged(sale.ctx, refund.ID), "a replay")

	inv, err = sale.svc.Get(sale.ctx, inv.ID)
	require.NoError(t, err)
	require.Len(t, inv.Payments, 2, "one payment back")
	back := inv.Payments[1]
	assert.Equal(t, int64(-249), back.AmountMinor)
	require.NotNil(t, back.Refund)
	assert.Equal(t, refund.ID, back.Refund.ID)
	assert.Equal(t, "POS-1", back.Refund.OrderNumber)
	assert.Equal(t, int64(0), inv.Settlement(sale.now).Balance)
	got := listRefunds(t, sale.db, sale.ctx, sale.orderID)
	assert.Equal(t, inv.ID, *got[0].InvoiceID)
	assert.Equal(t, back.ID, *got[0].InvoicePaymentID)
}
