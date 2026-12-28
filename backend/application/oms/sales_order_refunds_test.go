package oms_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type refundsFixture struct {
	orders     *stubSalesOrderRepo
	refunds    *stubSalesOrderRefundRepo
	activities *stubSalesOrderActivityRepo
	outbox     *eventrecordtest.Outbox
}

func newRefundsFixture(refunds ...omsDomain.SalesOrderRefund) refundsFixture {
	f := refundsFixture{
		orders:     &stubSalesOrderRepo{findByIDResult: &omsDomain.SalesOrder{ID: "order-1", NeedsManualRefundReview: true, CurrencyCode: "EUR"}},
		refunds:    &stubSalesOrderRefundRepo{list: refunds},
		activities: &stubSalesOrderActivityRepo{},
		outbox:     &eventrecordtest.Outbox{},
	}
	if len(refunds) > 0 {
		f.refunds.found = &refunds[0]
	}
	return f
}

var refundsToday = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func (f refundsFixture) useCase(t *testing.T) *appoms.SalesOrderRefundsUseCase {
	uc := appoms.NewSalesOrderRefundsUseCase(newMockGormDB(t), f.orders, f.refunds, f.activities, f.outbox)
	uc.Now = func() time.Time { return refundsToday }
	return uc
}

func openRefund(id string, amount int64) omsDomain.SalesOrderRefund {
	li := "li-" + id
	return omsDomain.SalesOrderRefund{ID: id, SalesOrderID: "order-1", LineItemID: &li, ItemName: "Product B",
		Quantity: 1, AmountMinorUnits: amount, CurrencyCode: "EUR", State: omsDomain.RefundStateOpen}
}

func markPaidInput(refundID string) appoms.MarkRefundPaidInput {
	return appoms.MarkRefundPaidInput{SalesOrderID: "order-1", RefundID: refundID, UserID: "user-1",
		Payment: omsDomain.RefundPayment{PaidOn: refundsToday.AddDate(0, 0, -1), Reference: "re_9"}}
}

func TestSalesOrderRefunds_MarkPaidLastOpenRefundClearsTheFlag(t *testing.T) {
	f := newRefundsFixture(openRefund("r-1", 545))

	got, err := f.useCase(t).MarkPaid(context.Background(), markPaidInput("r-1"))

	require.NoError(t, err)
	assert.Equal(t, omsDomain.RefundStatePaid, got.State)
	assert.Equal(t, "2026-12-23", got.PaidOn.Format(time.DateOnly))
	assert.Equal(t, "re_9", got.Reference)
	require.Len(t, f.refunds.saved, 1)
	assert.Equal(t, "r-1", f.refunds.saved[0].ID)

	require.Len(t, f.orders.updateCalls, 1)
	assert.Equal(t, map[string]any{"needs_manual_refund_review": false}, f.orders.updateCalls[0].Fields)

	require.Len(t, f.activities.created, 1)
	activity := f.activities.created[0]
	assert.Equal(t, omsDomain.ActivityTypeRefundPaid, activity.ActivityType)
	assert.Equal(t, "user-1", activity.UserID)
	var meta map[string]any
	require.NoError(t, json.Unmarshal(activity.Metadata, &meta))
	assert.Equal(t, map[string]any{"refund_id": "r-1", "item_name": "Product B", "amount_minor_units": float64(545),
		"currency_code": "EUR", "paid_on": "2026-12-23", "reference": "re_9"}, meta)

	assert.Equal(t, []string{"oms.sales_order_refund.paid", "oms.sales_order_activity.recorded", "payments.refund.issued", "oms.sales_order.updated"}, f.outbox.Subjects())
	paid := f.outbox.Events[0]
	assert.Equal(t, "r-1", paid.Payload["entity_id"])
	assert.Equal(t, map[string][2]any{"state": {"open", "paid"}, "dispatch_state": {"check_by_hand", "paid_by_hand"}, "paid_on": {nil, "2026-12-23"}, "reference": {"", "re_9"}}, paid.Changes())
	assert.Equal(t, "order-1", paid.Data()["sales_order_id"])
	assert.Equal(t, "by_hand", paid.Data()["how"])
	assert.Equal(t, map[string][2]any{"needs_manual_refund_review": {true, false}}, f.outbox.Events[3].Changes())
	assert.Equal(t, "refund_paid", f.outbox.Events[3].Data()["reason"])
}

func TestSalesOrderRefunds_MarkPaidKeepsTheFlagWhileAnotherIsOpen(t *testing.T) {
	f := newRefundsFixture(openRefund("r-1", 545), openRefund("r-2", 100))

	_, err := f.useCase(t).MarkPaid(context.Background(), markPaidInput("r-1"))

	require.NoError(t, err)
	assert.Empty(t, f.orders.updateCalls, "r-2 is still to be paid back")
	assert.Equal(t, []string{"oms.sales_order_refund.paid", "oms.sales_order_activity.recorded", "payments.refund.issued"}, f.outbox.Subjects())
}

// #342: a refund staff pay by hand is told to the customer like one its
// route paid, with what the order's refunds add up to.
func TestSalesOrderRefunds_MarkPaidTellsTheCustomer(t *testing.T) {
	f := newRefundsFixture(openRefund("r-1", 545), openRefund("r-2", 100))

	_, err := f.useCase(t).MarkPaid(context.Background(), markPaidInput("r-1"))

	require.NoError(t, err)
	issued := f.outbox.Events[2].Payload
	assert.Equal(t, "payments.refund.issued", f.outbox.Events[2].Subject)
	assert.Equal(t, "r-1", issued["refund_id"])
	assert.Equal(t, "order-1", issued["sales_order_id"])
	assert.Equal(t, "Product B", issued["item_name"])
	assert.Equal(t, float64(545), issued["amount_minor_units"])
	assert.Equal(t, float64(545), issued["refunded_total_minor_units"], "r-2 is not paid back yet")
	assert.Equal(t, "EUR", issued["currency_code"])
}

func TestSalesOrderRefunds_MarkPaidTwiceChangesNothing(t *testing.T) {
	paid := openRefund("r-1", 545)
	paidOn := refundsToday.AddDate(0, 0, -5)
	paid.State, paid.PaidOn, paid.Reference = omsDomain.RefundStatePaid, &paidOn, "first"
	f := newRefundsFixture(paid)

	got, err := f.useCase(t).MarkPaid(context.Background(), markPaidInput("r-1"))

	require.NoError(t, err)
	assert.Equal(t, "first", got.Reference, "the first payment stays")
	assert.Empty(t, f.refunds.saved)
	assert.Empty(t, f.activities.created)
	assert.Empty(t, f.outbox.Events, "no second event")
}

func TestSalesOrderRefunds_MarkPaidRefusesABadPayment(t *testing.T) {
	f := newRefundsFixture(openRefund("r-1", 545))
	in := markPaidInput("r-1")
	in.Payment.PaidOn = refundsToday.AddDate(0, 0, 1)

	_, err := f.useCase(t).MarkPaid(context.Background(), in)

	assert.ErrorIs(t, err, omsDomain.ErrRefundPaidOnInFuture)
	assert.Empty(t, f.refunds.saved)
}

func TestSalesOrderRefunds_MarkPaidUnknownRefundOrOrder(t *testing.T) {
	f := newRefundsFixture()
	_, err := f.useCase(t).MarkPaid(context.Background(), markPaidInput("missing"))
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderRefundNotFound)

	f = newRefundsFixture(openRefund("r-1", 545))
	f.orders.findByIDResult = nil
	_, err = f.useCase(t).MarkPaid(context.Background(), markPaidInput("r-1"))
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderNotFound)
}

func TestSalesOrderRefunds_MarkPaidFailsWhenTheEventCantBeRecorded(t *testing.T) {
	f := newRefundsFixture(openRefund("r-1", 545))
	f.outbox.Err = assert.AnError

	_, err := f.useCase(t).MarkPaid(context.Background(), markPaidInput("r-1"))

	assert.ErrorIs(t, err, assert.AnError)
}

func TestSalesOrderRefunds_MarkPaidFailsWhenSavingFails(t *testing.T) {
	f := newRefundsFixture(openRefund("r-1", 545))
	f.refunds.saveErr = assert.AnError

	_, err := f.useCase(t).MarkPaid(context.Background(), markPaidInput("r-1"))

	assert.ErrorIs(t, err, assert.AnError)
}

func TestSalesOrderRefunds_List(t *testing.T) {
	f := newRefundsFixture(openRefund("r-1", 545))

	got, err := f.useCase(t).List(context.Background(), "order-1")

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "r-1", got[0].ID)

	f.orders.findByIDResult = nil
	_, err = f.useCase(t).List(context.Background(), "order-1")
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderNotFound)
}

func TestSalesOrderRefunds_OpenMinorUnits(t *testing.T) {
	f := newRefundsFixture()
	f.refunds.open = map[string]int64{"order-1": 545}

	got, err := f.useCase(t).OpenMinorUnits(context.Background(), []string{"order-1", "order-2"})

	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"order-1": 545}, got)
	assert.Equal(t, []string{"order-1", "order-2"}, f.refunds.gotOpenIDs)

	got, err = f.useCase(t).OpenMinorUnits(context.Background(), nil)
	require.NoError(t, err)
	assert.Empty(t, got, "no orders, no query")

	f.refunds.openErr = assert.AnError
	_, err = f.useCase(t).OpenMinorUnits(context.Background(), []string{"order-1"})
	assert.ErrorIs(t, err, assert.AnError)
}

func TestSalesOrderRefunds_Get(t *testing.T) {
	f := newRefundsFixture(openRefund("r-1", 545))

	got, err := f.useCase(t).Get(context.Background(), "r-1")
	require.NoError(t, err)
	assert.Equal(t, "order-1", got.SalesOrderID)

	_, err = f.useCase(t).Get(context.Background(), "missing")
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderRefundNotFound)
}

// "Mark as paid" while the automatic refund is being sent is refused, so
// it is never paid twice.
func TestSalesOrderRefunds_MarkPaidWhileTheRefundIsBeingSentIsRefused(t *testing.T) {
	r := openRefund("r-1", 545)
	until := refundsToday.Add(5 * time.Minute)
	r.DispatchState, r.ClaimToken, r.ClaimedUntil = omsDomain.DispatchPending, "worker-1", &until
	f := newRefundsFixture(r)

	_, err := f.useCase(t).MarkPaid(context.Background(), markPaidInput("r-1"))

	assert.ErrorIs(t, err, omsDomain.ErrRefundBeingSent)
	assert.Empty(t, f.refunds.saved)
}
