package oms_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/integrations"
	invoicesDomain "github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/periods"
)

type stubRemovalInvoices struct {
	inv       *invoicesDomain.Invoice
	pays      []invoicesDomain.Payment
	orderOf   map[string]string
	deleted   []string
	deleteErr error
}

func (s *stubRemovalInvoices) PaymentsFromOrderInTx(context.Context, string) (*invoicesDomain.Invoice, []invoicesDomain.Payment, error) {
	return s.inv, s.pays, nil
}

func (s *stubRemovalInvoices) OrderOfPaymentInTx(_ context.Context, paymentID string) (string, error) {
	return s.orderOf[paymentID], nil
}

func (s *stubRemovalInvoices) DeletePaymentInTx(_ context.Context, invoiceID, paymentID string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	s.deleted = append(s.deleted, invoiceID+"/"+paymentID)
	return nil
}

type stubRemovalLocks struct{ lock periods.Lock }

func (s stubRemovalLocks) Lock(context.Context) (periods.Lock, error) { return s.lock, nil }

type removalFixture struct {
	orders     *stubSalesOrderRepo
	parts      *stubSalesOrderPaymentRepo
	origins    *stubOrigins
	invoices   *stubRemovalInvoices
	activities *stubSalesOrderActivityRepo
	outbox     *stubOutboxRepo
	locks      *stubRemovalLocks
	uc         *appoms.SalesOrderPaymentRemovalUseCase
}

var removalPaidAt = time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC)

// newRemovalFixture: order-1 is processing, paid, from a manual sale, with
// invoice inv-1 whose payment pay-1 was recorded from it.
func newRemovalFixture(t *testing.T) *removalFixture {
	order := omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing, DatePaid: &removalPaidAt}
	pay := invoicesDomain.Payment{ID: "pay-1", InvoiceID: "inv-1", PaidOn: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), AmountMinor: 4235}
	f := &removalFixture{
		orders:     &stubSalesOrderRepo{findByIDResult: &order},
		parts:      &stubSalesOrderPaymentRepo{byOrder: omsDomain.SalesOrderPayments{{Method: "Cash", AmountMinorUnits: 4235}}},
		origins:    &stubOrigins{},
		invoices:   &stubRemovalInvoices{inv: &invoicesDomain.Invoice{ID: "inv-1", Number: "2026-0007"}, pays: []invoicesDomain.Payment{pay}, orderOf: map[string]string{"pay-1": "order-1"}},
		activities: &stubSalesOrderActivityRepo{},
		outbox:     &stubOutboxRepo{},
		locks:      &stubRemovalLocks{},
	}
	f.uc = appoms.NewSalesOrderPaymentRemovalUseCase(appoms.PaymentRemovalDeps{
		DB: newMockGormDB(t), Orders: f.orders, Parts: f.parts, Origins: f.origins, Invoices: f.invoices,
		Activities: f.activities, Locks: f.locks, Outbox: f.outbox,
	})
	return f
}

func (f *removalFixture) event(t *testing.T, subject string) map[string]any {
	t.Helper()
	for i, s := range f.outbox.calls {
		if s == subject {
			var out map[string]any
			require.NoError(t, json.Unmarshal(f.outbox.payloads[i], &out))
			return out
		}
	}
	t.Fatalf("no %s among %v", subject, f.outbox.calls)
	return nil
}

func (f *removalFixture) assertOrderUnpaid(t *testing.T) {
	t.Helper()
	require.Len(t, f.orders.updateCalls, 1)
	fields := f.orders.updateCalls[0].Fields
	assert.Nil(t, fields["date_paid"])
	assert.Contains(t, fields, "date_paid")
	assert.Equal(t, string(omsDomain.SalesOrderStatusAwaitingPayment), fields["status"])
	assert.Equal(t, []string{"order-1"}, f.parts.deleted)
	require.Len(t, f.activities.created, 1)
	assert.Equal(t, omsDomain.ActivityTypePaymentRemoved, f.activities.created[0].ActivityType)
}

func (f *removalFixture) assertOrderUntouched(t *testing.T) {
	t.Helper()
	assert.Empty(t, f.orders.updateCalls)
	assert.Empty(t, f.parts.deleted)
	assert.Empty(t, f.activities.created)
	assert.NotContains(t, f.outbox.calls, "oms.sales_order.payment_removed")
}

func TestRemoveSalesOrderPayment_fromTheOrderDeletesItsInvoicePayment(t *testing.T) {
	f := newRemovalFixture(t)

	got, err := f.uc.RemoveFromOrder(context.Background(), "order-1", "user-1")

	require.NoError(t, err)
	assert.Equal(t, omsDomain.SalesOrderStatusAwaitingPayment, got.Status)
	assert.Nil(t, got.DatePaid)
	assert.NoError(t, got.CanMarkPaid(), "it can be marked paid again")
	assert.Equal(t, []string{"inv-1/pay-1"}, f.invoices.deleted, "the invoice payment goes through DeletePaymentInTx, which raises its own event")
	f.assertOrderUnpaid(t)
	assert.Equal(t, "user-1", f.activities.created[0].UserID)
	assert.Contains(t, f.activities.created[0].Summary, "2026-0007")
	var meta map[string]any
	require.NoError(t, json.Unmarshal(f.activities.created[0].Metadata, &meta))
	assert.Equal(t, "processing", meta["previous_status"], "the status it had, to give back when paid again")
	assert.NotEmpty(t, meta["removed_at"])
	assert.Equal(t, f.orders.updateCalls[0].Fields["updated_at"].(time.Time).Format(time.RFC3339Nano), meta["removed_at"])

	e := f.event(t, "oms.sales_order.payment_removed")
	assert.Equal(t, "order-1", e["entity_id"])
	changes := e["changes"].(map[string]any)
	assert.Equal(t, map[string]any{"before": "processing", "after": "awaiting_payment"}, changes["status"])
	assert.Equal(t, map[string]any{"before": float64(1), "after": float64(0)}, changes["payment_parts"])
	assert.NotNil(t, changes["date_paid"].(map[string]any)["before"])
	assert.Nil(t, changes["date_paid"].(map[string]any)["after"])
	data := e["data"].(map[string]any)
	assert.Equal(t, "order", data["source"])
	assert.Equal(t, "inv-1", data["invoice_id"])
	assert.Equal(t, []any{"pay-1"}, data["invoice_payment_ids"])
	assert.Contains(t, f.outbox.calls, "oms.sales_order.status_changed")
	assert.Contains(t, f.outbox.calls, "oms.sales_order_activity.recorded")
}

func TestRemoveSalesOrderPayment_anOrderWithoutInvoiceOnlyLosesItsOwnPayment(t *testing.T) {
	f := newRemovalFixture(t)
	f.invoices.inv, f.invoices.pays = nil, nil

	_, err := f.uc.RemoveFromOrder(context.Background(), "order-1", "user-1")

	require.NoError(t, err)
	assert.Empty(t, f.invoices.deleted)
	f.assertOrderUnpaid(t)
	data := f.event(t, "oms.sales_order.payment_removed")["data"].(map[string]any)
	assert.NotContains(t, data, "invoice_id")
}

func TestRemoveSalesOrderPayment_fromTheInvoiceClearsTheOrder(t *testing.T) {
	f := newRemovalFixture(t)

	require.NoError(t, f.uc.RemoveFromInvoice(context.Background(), "inv-1", "pay-1", "user-1"))

	assert.Equal(t, []string{"inv-1/pay-1"}, f.invoices.deleted)
	f.assertOrderUnpaid(t)
	data := f.event(t, "oms.sales_order.payment_removed")["data"].(map[string]any)
	assert.Equal(t, "invoice", data["source"])
}

func TestRemoveSalesOrderPayment_anInvoicePaymentFromElsewhereIsOnlyDeleted(t *testing.T) {
	f := newRemovalFixture(t)

	require.NoError(t, f.uc.RemoveFromInvoice(context.Background(), "inv-1", "pay-typed", "user-1"))

	assert.Equal(t, []string{"inv-1/pay-typed"}, f.invoices.deleted)
	f.assertOrderUntouched(t)
}

func TestRemoveSalesOrderPayment_fromTheInvoiceOfAnOrderNoLongerPaid(t *testing.T) {
	f := newRemovalFixture(t)
	f.orders.findByIDResult.Status, f.orders.findByIDResult.DatePaid = omsDomain.SalesOrderStatusAwaitingPayment, nil

	require.NoError(t, f.uc.RemoveFromInvoice(context.Background(), "inv-1", "pay-1", "user-1"))

	assert.Equal(t, []string{"inv-1/pay-1"}, f.invoices.deleted)
	f.assertOrderUntouched(t)
}

func TestRemoveSalesOrderPayment_refusals(t *testing.T) {
	banked := "bank-tx-1"
	vatFiled := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		setup func(f *removalFixture)
		want  error
	}{
		{"refunded", func(f *removalFixture) { f.orders.findByIDResult.Status = omsDomain.SalesOrderStatusRefunded }, omsDomain.ErrPaymentRemovalRefunded},
		{"partially refunded", func(f *removalFixture) { f.orders.findByIDResult.Status = omsDomain.SalesOrderStatusPartiallyRefunded }, omsDomain.ErrPaymentRemovalRefunded},
		{"a WooCommerce order", func(f *removalFixture) { f.origins.source = integrations.OriginWooCommerce }, omsDomain.ErrPaymentRemovalChannel},
		{"matched to the bank", func(f *removalFixture) { f.invoices.pays[0].BankTransactionID = &banked }, omsDomain.ErrPaymentRemovalBanked},
		{"in a filed VAT period", func(f *removalFixture) { f.locks.lock = periods.Lock{VATTo: &vatFiled} }, omsDomain.ErrPaymentRemovalLocked},
	}
	for _, c := range cases {
		t.Run(c.name+" on the order", func(t *testing.T) {
			f := newRemovalFixture(t)
			c.setup(f)
			_, err := f.uc.RemoveFromOrder(context.Background(), "order-1", "user-1")
			assert.ErrorIs(t, err, c.want)
			assert.Empty(t, f.invoices.deleted)
			f.assertOrderUntouched(t)
		})
		t.Run(c.name+" on the invoice", func(t *testing.T) {
			f := newRemovalFixture(t)
			c.setup(f)
			err := f.uc.RemoveFromInvoice(context.Background(), "inv-1", "pay-1", "user-1")
			assert.ErrorIs(t, err, c.want)
			assert.Empty(t, f.invoices.deleted)
			f.assertOrderUntouched(t)
		})
	}
}

func TestRemoveSalesOrderPayment_anOrderItsInvoicePaidIsUnpaidOnTheInvoice(t *testing.T) {
	f := newRemovalFixture(t)
	f.invoices.pays = nil
	f.activities.listBySalesOrder = []omsDomain.SalesOrderActivity{{ActivityType: omsDomain.ActivityTypePaidByInvoice,
		Metadata: omsDomain.PaymentActivityMetadata("inv-1", "2026-0007")}}

	_, err := f.uc.RemoveFromOrder(context.Background(), "order-1", "user-1")

	assert.ErrorIs(t, err, omsDomain.ErrPaymentRemovalPaidByInvoice)
	f.assertOrderUntouched(t)
}

func TestRemoveSalesOrderPayment_failingInvoiceSideStopsBeforeTheOrder(t *testing.T) {
	f := newRemovalFixture(t)
	f.invoices.deleteErr = errors.New("journal is busy")

	_, err := f.uc.RemoveFromOrder(context.Background(), "order-1", "user-1")
	require.Error(t, err)
	f.assertOrderUntouched(t)

	f = newRemovalFixture(t)
	f.invoices.deleteErr = errors.New("journal is busy")
	require.Error(t, f.uc.RemoveFromInvoice(context.Background(), "inv-1", "pay-1", "user-1"))
	f.assertOrderUntouched(t)
}

func TestRemoveSalesOrderPayment_failingOrderSideFailsTheWhole(t *testing.T) {
	f := newRemovalFixture(t)
	f.orders.updateErr = errors.New("row locked")

	_, err := f.uc.RemoveFromOrder(context.Background(), "order-1", "user-1")
	require.Error(t, err, "the transaction the invoice payment was deleted in rolls back")
	assert.NotContains(t, f.outbox.calls, "oms.sales_order.payment_removed")

	f = newRemovalFixture(t)
	f.parts.deleteErr = errors.New("row locked")
	require.Error(t, f.uc.RemoveFromInvoice(context.Background(), "inv-1", "pay-1", "user-1"))
	assert.Empty(t, f.orders.updateCalls)
}

func TestRemoveSalesOrderPayment_checkSaysWhyAndWhatGoesWithIt(t *testing.T) {
	f := newRemovalFixture(t)
	got, err := f.uc.Check(context.Background(), "order-1")
	require.NoError(t, err)
	assert.NoError(t, got.Refusal)
	require.NotNil(t, got.Invoice)
	assert.Equal(t, "inv-1", got.Invoice.ID)
	assert.Equal(t, []string{"pay-1"}, got.InvoicePaymentIDs)
	f.assertOrderUntouched(t)

	f = newRemovalFixture(t)
	f.origins.source = integrations.OriginWooCommerce
	got, err = f.uc.Check(context.Background(), "order-1")
	require.NoError(t, err)
	assert.ErrorIs(t, got.Refusal, omsDomain.ErrPaymentRemovalChannel)
}
