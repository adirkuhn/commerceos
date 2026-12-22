package oms_test

import (
	"context"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubOrderUpdater struct {
	calls []appoms.UpdateSalesOrderInput
}

func (s *stubOrderUpdater) Execute(_ context.Context, id string, in appoms.UpdateSalesOrderInput) (*omsDomain.SalesOrder, error) {
	s.calls = append(s.calls, in)
	o := omsDomain.SalesOrder{ID: id}
	if in.Status != nil {
		o.Status = *in.Status
	}
	o.DatePaid = in.DatePaid
	return &o, nil
}

type paymentFixture struct {
	orders     *stubSalesOrderRepo
	updater    *stubOrderUpdater
	activities *stubSalesOrderActivityRepo
	outbox     *eventrecordtest.Outbox
	uc         *appoms.SalesOrderPaymentUseCase
}

func newPaymentFixture(t *testing.T, order omsDomain.SalesOrder, log ...omsDomain.SalesOrderActivity) paymentFixture {
	f := paymentFixture{
		orders: &stubSalesOrderRepo{findByIDResult: &order}, updater: &stubOrderUpdater{},
		activities: &stubSalesOrderActivityRepo{listBySalesOrder: log}, outbox: &eventrecordtest.Outbox{},
	}
	f.uc = appoms.NewSalesOrderPaymentUseCase(newMockGormDBN(t, 2), f.orders, f.updater, f.activities, f.outbox)
	return f
}

func TestMarkSalesOrderPaid_movesToProcessingWithAPaidDate(t *testing.T) {
	for _, s := range []omsDomain.SalesOrderStatus{omsDomain.SalesOrderStatusAwaitingPayment, omsDomain.SalesOrderStatusPending, omsDomain.SalesOrderStatusOnHold} {
		t.Run(string(s), func(t *testing.T) {
			f := newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: s})

			got, err := f.uc.MarkPaid(context.Background(), "order-1", "user-1")

			require.NoError(t, err)
			require.Len(t, f.updater.calls, 1)
			assert.Equal(t, omsDomain.SalesOrderStatusProcessing, *f.updater.calls[0].Status)
			require.NotNil(t, f.updater.calls[0].DatePaid)
			assert.WithinDuration(t, time.Now(), *f.updater.calls[0].DatePaid, time.Minute)
			assert.Equal(t, omsDomain.SalesOrderStatusProcessing, got.Status)
			require.Len(t, f.activities.created, 1)
			a := f.activities.created[0]
			assert.Equal(t, omsDomain.ActivityTypeMarkedPaid, a.ActivityType)
			assert.Equal(t, "user-1", a.UserID)
			assert.Equal(t, "order-1", a.SalesOrderID)
			assert.Equal(t, []string{"oms.sales_order_activity.recorded"}, f.outbox.Subjects())
		})
	}
}

func TestMarkSalesOrderPaid_refusesAPaidOrCancelledOrder(t *testing.T) {
	f := newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing})
	_, err := f.uc.MarkPaid(context.Background(), "order-1", "user-1")
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderAlreadyPaid)

	f = newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusCancelled})
	_, err = f.uc.MarkPaid(context.Background(), "order-1", "user-1")
	assert.ErrorIs(t, err, omsDomain.ErrSalesOrderNotPayable)
	assert.Empty(t, f.updater.calls)
	assert.Empty(t, f.activities.created)
}

func TestSalesOrderPaidByInvoice_paysAWaitingOrder(t *testing.T) {
	f := newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusAwaitingPayment})

	require.NoError(t, f.uc.PaidByInvoice(context.Background(), "order-1", "inv-1", "2026-0001"))

	require.Len(t, f.updater.calls, 1)
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, *f.updater.calls[0].Status)
	require.Len(t, f.activities.created, 1)
	a := f.activities.created[0]
	assert.Equal(t, omsDomain.ActivityTypePaidByInvoice, a.ActivityType)
	assert.Equal(t, omsDomain.SystemUserID, a.UserID)
	assert.Equal(t, "Paid through invoice 2026-0001", a.Summary)
	assert.True(t, omsDomain.LastPaidByInvoice(f.activities.created, "inv-1"))
}

func TestSalesOrderPaidByInvoice_leavesPaidShippedOrCancelledOrdersAlone(t *testing.T) {
	paid := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	for _, o := range []omsDomain.SalesOrder{
		{ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing},
		{ID: "order-1", Status: omsDomain.SalesOrderStatusShipped},
		{ID: "order-1", Status: omsDomain.SalesOrderStatusCancelled},
		{ID: "order-1", Status: omsDomain.SalesOrderStatusAwaitingPayment, DatePaid: &paid},
	} {
		f := newPaymentFixture(t, o)
		require.NoError(t, f.uc.PaidByInvoice(context.Background(), "order-1", "inv-1", "2026-0001"), o.Status)
		assert.Empty(t, f.updater.calls, o.Status)
		assert.Empty(t, f.activities.created, o.Status)
	}
}

func paidByInvoice(invoiceID string) omsDomain.SalesOrderActivity {
	return omsDomain.SalesOrderActivity{ActivityType: omsDomain.ActivityTypePaidByInvoice, Metadata: omsDomain.PaymentActivityMetadata(invoiceID, "2026-0001")}
}

func TestSalesOrderUnpaidByInvoice_revertsAnOrderThatInvoicePaid(t *testing.T) {
	f := newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing}, paidByInvoice("inv-1"))

	require.NoError(t, f.uc.UnpaidByInvoice(context.Background(), "order-1", "inv-1", "2026-0001"))

	require.Len(t, f.updater.calls, 1)
	assert.Equal(t, omsDomain.SalesOrderStatusAwaitingPayment, *f.updater.calls[0].Status)
	assert.True(t, f.updater.calls[0].ClearDatePaid)
	require.Len(t, f.activities.created, 1)
	assert.Equal(t, omsDomain.ActivityTypeUnpaidByInvoice, f.activities.created[0].ActivityType)
}

func TestSalesOrderUnpaidByInvoice_leavesOtherOrdersAlone(t *testing.T) {
	cases := map[string]paymentFixture{
		"packed already":       newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing, Packed: true}, paidByInvoice("inv-1")),
		"shipped":              newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusShipped}, paidByInvoice("inv-1")),
		"paid by another one":  newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing}, paidByInvoice("inv-2")),
		"paid some other way":  newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing}),
		"still waiting anyway": newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusAwaitingPayment}, paidByInvoice("inv-1")),
	}
	for name, f := range cases {
		require.NoError(t, f.uc.UnpaidByInvoice(context.Background(), "order-1", "inv-1", "2026-0001"), name)
		assert.Empty(t, f.updater.calls, name)
		assert.Empty(t, f.activities.created, name)
	}
}

// #282: an order whose payment was removed from it when completed is
// completed again once paid -- unless it was changed since the removal.
func TestMarkSalesOrderPaid_givesBackTheStatusAPaymentRemovalTook(t *testing.T) {
	removedAt := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	log := omsDomain.SalesOrderActivity{ActivityType: omsDomain.ActivityTypePaymentRemoved,
		Metadata: omsDomain.PaymentRemovedMetadata("", "", omsDomain.SalesOrderStatusCompleted, removedAt)}

	f := newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusAwaitingPayment, UpdatedAt: removedAt}, log)
	_, err := f.uc.MarkPaid(context.Background(), "order-1", "user-1")
	require.NoError(t, err)
	assert.Equal(t, omsDomain.SalesOrderStatusCompleted, *f.updater.calls[0].Status)

	f = newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusAwaitingPayment, UpdatedAt: removedAt.Add(time.Hour)}, log)
	_, err = f.uc.MarkPaid(context.Background(), "order-1", "user-1")
	require.NoError(t, err)
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, *f.updater.calls[0].Status, "changed by staff after the removal: processing")

	f = newPaymentFixture(t, omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusAwaitingPayment, UpdatedAt: removedAt}, log)
	require.NoError(t, f.uc.PaidByInvoice(context.Background(), "order-1", "inv-1", "2026-0001"))
	assert.Equal(t, omsDomain.SalesOrderStatusCompleted, *f.updater.calls[0].Status, "paid through its invoice the same way")
}
