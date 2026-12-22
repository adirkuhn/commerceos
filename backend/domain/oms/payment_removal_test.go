package oms_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func TestSalesOrder_CanRemovePayment(t *testing.T) {
	paidAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	paid := func(s omsDomain.SalesOrderStatus) omsDomain.SalesOrder {
		return omsDomain.SalesOrder{Status: s, DatePaid: &paidAt}
	}
	cases := []struct {
		name  string
		order omsDomain.SalesOrder
		facts omsDomain.PaymentRemovalFacts
		want  error
	}{
		{"a paid order", paid(omsDomain.SalesOrderStatusProcessing), omsDomain.PaymentRemovalFacts{}, nil},
		{"a completed till sale", paid(omsDomain.SalesOrderStatusCompleted), omsDomain.PaymentRemovalFacts{}, nil},
		{"pending with a paid date", paid(omsDomain.SalesOrderStatusPending), omsDomain.PaymentRemovalFacts{}, nil},
		{"refunded", paid(omsDomain.SalesOrderStatusRefunded), omsDomain.PaymentRemovalFacts{}, omsDomain.ErrPaymentRemovalRefunded},
		{"partially refunded", paid(omsDomain.SalesOrderStatusPartiallyRefunded), omsDomain.PaymentRemovalFacts{}, omsDomain.ErrPaymentRemovalRefunded},
		{"cancelled", paid(omsDomain.SalesOrderStatusCancelled), omsDomain.PaymentRemovalFacts{}, omsDomain.ErrPaymentRemovalCancelled},
		{"failed", omsDomain.SalesOrder{Status: omsDomain.SalesOrderStatusFailed}, omsDomain.PaymentRemovalFacts{}, omsDomain.ErrPaymentRemovalCancelled},
		{"not paid", omsDomain.SalesOrder{Status: omsDomain.SalesOrderStatusAwaitingPayment}, omsDomain.PaymentRemovalFacts{}, omsDomain.ErrPaymentRemovalNotPaid},
		{"the channel owns it", paid(omsDomain.SalesOrderStatusProcessing), omsDomain.PaymentRemovalFacts{ChannelOwnsPayment: true}, omsDomain.ErrPaymentRemovalChannel},
		{"paid by its invoice", paid(omsDomain.SalesOrderStatusProcessing), omsDomain.PaymentRemovalFacts{PaidByInvoice: true}, omsDomain.ErrPaymentRemovalPaidByInvoice},
		{"matched to the bank", paid(omsDomain.SalesOrderStatusProcessing), omsDomain.PaymentRemovalFacts{Banked: true}, omsDomain.ErrPaymentRemovalBanked},
		{"in a locked period", paid(omsDomain.SalesOrderStatusProcessing), omsDomain.PaymentRemovalFacts{Locked: true}, omsDomain.ErrPaymentRemovalLocked},
		{"refunded wins over the channel", paid(omsDomain.SalesOrderStatusRefunded), omsDomain.PaymentRemovalFacts{ChannelOwnsPayment: true}, omsDomain.ErrPaymentRemovalRefunded},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.order.CanRemovePayment(c.facts)
			if c.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestSalesOrder_WithoutPayment(t *testing.T) {
	paidAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		from, want omsDomain.SalesOrderStatus
	}{
		{omsDomain.SalesOrderStatusProcessing, omsDomain.SalesOrderStatusAwaitingPayment},
		{omsDomain.SalesOrderStatusShipped, omsDomain.SalesOrderStatusAwaitingPayment},
		{omsDomain.SalesOrderStatusCompleted, omsDomain.SalesOrderStatusAwaitingPayment},
		{omsDomain.SalesOrderStatusPending, omsDomain.SalesOrderStatusPending},
		{omsDomain.SalesOrderStatusOnHold, omsDomain.SalesOrderStatusOnHold},
		{omsDomain.SalesOrderStatusAwaitingPayment, omsDomain.SalesOrderStatusAwaitingPayment},
	}
	for _, c := range cases {
		t.Run(string(c.from), func(t *testing.T) {
			order := omsDomain.SalesOrder{Status: c.from, DatePaid: &paidAt,
				Payments: omsDomain.SalesOrderPayments{{Method: "Cash", AmountMinorUnits: 1250}}}

			got := order.WithoutPayment()

			assert.Equal(t, c.want, got.Status)
			assert.Nil(t, got.DatePaid)
			assert.Empty(t, got.Payments)
			assert.NotEqual(t, omsDomain.PaymentStatusPaid, got.PaymentStatus())
			assert.NoError(t, got.CanMarkPaid(), "it can be marked paid again")
			assert.NotNil(t, order.DatePaid, "the order it came from is left as it was")
		})
	}
}

func TestLastPaidByInvoice_stopsAtARemovedPayment(t *testing.T) {
	log := []omsDomain.SalesOrderActivity{
		{ActivityType: omsDomain.ActivityTypePaymentRemoved},
		{ActivityType: omsDomain.ActivityTypePaidByInvoice, Metadata: omsDomain.PaymentActivityMetadata("inv-1", "2026-0001")},
	}
	assert.False(t, omsDomain.LastPaidByInvoice(log, "inv-1"))
}

func TestIsPaymentRemovalRefusal(t *testing.T) {
	assert.True(t, omsDomain.IsPaymentRemovalRefusal(fmt.Errorf("removeSalesOrderPayment: %w", omsDomain.ErrPaymentRemovalBanked)))
	assert.False(t, omsDomain.IsPaymentRemovalRefusal(omsDomain.ErrSalesOrderNotFound))
}

func TestSalesOrder_StatusWhenPaid(t *testing.T) {
	removedAt := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	removed := func(previous omsDomain.SalesOrderStatus) omsDomain.SalesOrderActivity {
		return omsDomain.SalesOrderActivity{ActivityType: omsDomain.ActivityTypePaymentRemoved,
			Metadata: omsDomain.PaymentRemovedMetadata("", "", previous, removedAt)}
	}
	waiting := omsDomain.SalesOrder{Status: omsDomain.SalesOrderStatusAwaitingPayment, UpdatedAt: removedAt}

	assert.Equal(t, omsDomain.SalesOrderStatusCompleted, waiting.StatusWhenPaid([]omsDomain.SalesOrderActivity{removed(omsDomain.SalesOrderStatusCompleted)}),
		"a completed sale whose payment was removed is completed again")
	assert.Equal(t, omsDomain.SalesOrderStatusShipped, waiting.StatusWhenPaid([]omsDomain.SalesOrderActivity{
		{ActivityType: omsDomain.ActivityTypeMarkedPicked}, removed(omsDomain.SalesOrderStatusShipped)}))

	changed := waiting
	changed.UpdatedAt = removedAt.Add(time.Minute)
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, changed.StatusWhenPaid([]omsDomain.SalesOrderActivity{removed(omsDomain.SalesOrderStatusCompleted)}),
		"staff changed the order after the removal: their change stands")
	onHold := omsDomain.SalesOrder{Status: omsDomain.SalesOrderStatusOnHold, UpdatedAt: removedAt}
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, onHold.StatusWhenPaid([]omsDomain.SalesOrderActivity{removed(omsDomain.SalesOrderStatusCompleted)}),
		"staff moved it to another status")
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, waiting.StatusWhenPaid([]omsDomain.SalesOrderActivity{
		{ActivityType: omsDomain.ActivityTypeMarkedPaid}, removed(omsDomain.SalesOrderStatusCompleted)}), "only the latest payment activity counts")
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, waiting.StatusWhenPaid([]omsDomain.SalesOrderActivity{
		removed(""), removed(omsDomain.SalesOrderStatusCompleted)}), "the latest removal kept its status")
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, waiting.StatusWhenPaid([]omsDomain.SalesOrderActivity{removed(omsDomain.SalesOrderStatusProcessing)}))
	assert.Equal(t, omsDomain.SalesOrderStatusProcessing, waiting.StatusWhenPaid(nil))
}
