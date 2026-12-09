package oms

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// awaiting_payment is CommerceOS's own status for an order made here that
// is not paid yet: the stock is taken (it is a sale), it can be picked,
// packed and edited, and it becomes processing once paid.
func TestAwaitingPayment_isASaleNotPaidYet(t *testing.T) {
	s := SalesOrderStatusAwaitingPayment
	assert.Contains(t, SalesOrderStatuses(), s)
	assert.True(t, s.ReducesStock(), "the stock is taken")
	assert.False(t, s.Restocks())
	assert.True(t, s.CountsAsRevenue())
	assert.True(t, s.IsPickable())
	assert.Contains(t, PickableStatuses(), s)
	assert.False(t, s.ExpectsPaymentRecord(), "nothing was paid, so no payment info is missing")
	assert.NoError(t, SalesOrder{Status: s}.Editable(SalesOrderSourceManual))

	assert.Equal(t, PaymentStatusAwaitingPayment, SalesOrder{Status: s}.PaymentStatus())
	paid := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	assert.Equal(t, PaymentStatusPaid, SalesOrder{Status: s, DatePaid: &paid}.PaymentStatus())
}

func TestAwaitingPayment_channelStatus(t *testing.T) {
	// Pushed to Woo as on-hold; reading that echo back changes nothing.
	assert.False(t, SalesOrderStatusAwaitingPayment.AcceptsChannelStatus(SalesOrderStatusOnHold))
	assert.True(t, SalesOrderStatusAwaitingPayment.AcceptsChannelStatus(SalesOrderStatusProcessing), "paid on the channel")
	assert.True(t, SalesOrderStatusAwaitingPayment.AcceptsChannelStatus(SalesOrderStatusCancelled))
	assert.True(t, SalesOrderStatusPending.AcceptsChannelStatus(SalesOrderStatusOnHold), "unchanged for other statuses")
}

func TestSalesOrder_CanMarkPaid(t *testing.T) {
	paid := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	for _, s := range []SalesOrderStatus{SalesOrderStatusAwaitingPayment, SalesOrderStatusPending, SalesOrderStatusOnHold} {
		assert.NoError(t, SalesOrder{Status: s}.CanMarkPaid(), s)
		assert.ErrorIs(t, SalesOrder{Status: s, DatePaid: &paid}.CanMarkPaid(), ErrSalesOrderAlreadyPaid, s)
	}
	for _, s := range []SalesOrderStatus{SalesOrderStatusProcessing, SalesOrderStatusShipped, SalesOrderStatusCompleted, SalesOrderStatusPartiallyRefunded, SalesOrderStatusRefunded} {
		assert.ErrorIs(t, SalesOrder{Status: s}.CanMarkPaid(), ErrSalesOrderAlreadyPaid, s)
	}
	for _, s := range []SalesOrderStatus{SalesOrderStatusCancelled, SalesOrderStatusFailed} {
		assert.ErrorIs(t, SalesOrder{Status: s}.CanMarkPaid(), ErrSalesOrderNotPayable, s)
	}
}
