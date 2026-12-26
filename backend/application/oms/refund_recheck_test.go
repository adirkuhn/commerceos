package oms_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/channels/woorefundtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// A refund paid through the WooCommerce gateway is read again the payment
// method's "check again after" later (#295, part 3): the Revolut plugin
// deletes the WooCommerce refund when Revolut refuses it afterwards.

func newRecheckFixture(t *testing.T, hours int, refunds ...omsDomain.SalesOrderRefund) *wooDispatchFixture {
	if len(refunds) == 0 {
		refunds = []omsDomain.SalesOrderRefund{wooDispatchRefund("r1", 545, dispatchStart)}
	}
	f := newWooDispatchFixture(t, refunds...)
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundThroughGateway, RecheckAfterHours: hours})
	return f
}

func TestRefundRecheck_aRefundPaidThroughTheGatewayIsDueTheSettingsHoursLater(t *testing.T) {
	f := newRecheckFixture(t, 48)

	f.run()

	r := f.store.get("r1")
	require.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch())
	require.NotNil(t, r.RecheckDueAt)
	assert.Equal(t, dispatchStart.Add(48*time.Hour), *r.RecheckDueAt)
	assert.Nil(t, r.RecheckedAt)
}

func TestRefundRecheck_offWhenTheSettingIsZero(t *testing.T) {
	f := newRecheckFixture(t, 0)

	f.run()
	f.later(720 * time.Hour)
	f.shop.Delete("901")
	f.run()

	r := f.store.get("r1")
	assert.Nil(t, r.RecheckDueAt)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch(), "never read again")
	assert.Zero(t, f.outbox.count(events.SalesOrderRefundDisappeared.Subject))
}

func TestRefundRecheck_stillThereStaysPaidAndIsCheckedOnce(t *testing.T) {
	f := newRecheckFixture(t, 48)
	f.run()

	f.later(47 * time.Hour)
	f.run()
	assert.Nil(t, f.store.get("r1").RecheckedAt, "not due yet")

	f.later(time.Hour)
	f.run()
	f.later(time.Hour)
	f.run()

	r := f.store.get("r1")
	require.NotNil(t, r.RecheckedAt)
	assert.Equal(t, dispatchStart.Add(48*time.Hour), *r.RecheckedAt)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch())
	assert.Equal(t, "conn-1:901", r.ChannelRefundReference)
	assert.Empty(t, r.ClaimToken, "no longer held")
	assert.Equal(t, 1, f.outbox.count(events.SalesOrderRefundRecheckConfirmed.Subject), "read again once")
	assert.Len(t, f.shop.Created(), 1, "nothing sent")
	f.assertShopNeverPaidTwice()
}

func TestRefundRecheck_goneIsCheckedByHandOnRefundsToPay(t *testing.T) {
	f := newRecheckFixture(t, 48)
	f.run()
	require.False(t, f.orders.orders["order-1"].NeedsManualRefundReview)

	f.later(48 * time.Hour)
	f.shop.Delete("901")
	f.run()

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchCheckByHand, r.Dispatch())
	assert.Equal(t, omsDomain.CheckDisappeared, r.CheckOutcome)
	assert.Equal(t, omsDomain.RefundStateOpen, r.State, "the customer is owed it again")
	assert.Empty(t, r.ChannelRefundReference)
	assert.Contains(t, r.LastError, "conn-1:901")
	assert.True(t, f.orders.orders["order-1"].NeedsManualRefundReview, "the order shows a refund to pay by hand")
	assert.Equal(t, 1, f.outbox.count(events.SalesOrderRefundDisappeared.Subject))
	assert.Len(t, f.shop.Created(), 1, "nothing sent by itself")
	assert.True(t, r.CanTryAgain())
	assert.Equal(t, []omsDomain.RefundSendMode{omsDomain.RefundSendThroughGateway, omsDomain.RefundSendRecordOnly}, f.d.StaffSendModes(r))
}

// After it disappeared staff send it again: the shop is read first, the
// refund is made again, and paid once in all.
func TestRefundRecheck_goneAndSentAgainIsPaidOnce(t *testing.T) {
	f := newRecheckFixture(t, 48)
	f.run()
	f.later(48 * time.Hour)
	f.shop.Delete("901")
	f.run()

	_, err := f.d.Send(staffCtx(), appoms.SendRefundInput{SalesOrderID: "order-1", RefundID: "r1", Mode: omsDomain.RefundSendThroughGateway})
	require.NoError(t, err)
	f.later(time.Minute)
	f.run()

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch())
	assert.Len(t, f.shop.Created(), 2)
	assert.Equal(t, int64(545), f.shop.MoneyLeft("r1"), "paid once")
	require.NotNil(t, r.RecheckDueAt, "read again once more")
	assert.Equal(t, f.now.Add(48*time.Hour), *r.RecheckDueAt)
	assert.Nil(t, r.RecheckedAt)
	f.assertShopNeverPaidTwice()
}

func TestRefundRecheck_anUnreadableShopMovesTheCheckOnAndChangesNothing(t *testing.T) {
	f := newRecheckFixture(t, 48)
	f.run()
	f.later(48 * time.Hour)
	f.shop.ReadFails = 1
	f.run()

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch(), "never flipped on an unclear read")
	assert.Nil(t, r.RecheckedAt)
	assert.Equal(t, f.now.Add(time.Hour), *r.RecheckDueAt)
	assert.NotEmpty(t, r.LastError)
	assert.Empty(t, r.ClaimToken)
	assert.Equal(t, 1, f.outbox.count(events.SalesOrderRefundRecheckDeferred.Subject))

	f.later(time.Hour)
	f.run()
	r = f.store.get("r1")
	assert.NotNil(t, r.RecheckedAt)
	assert.Empty(t, r.LastError)
	assert.Equal(t, 1, f.outbox.count(events.SalesOrderRefundRecheckConfirmed.Subject))
}

// The shop's connection gone (or its key refused, as a firewall may do
// for a while) is no answer about the refund: it stays paid and is read
// again later, less often.
func TestRefundRecheck_aRefusedReadMovesTheCheckOnLonger(t *testing.T) {
	f := newRecheckFixture(t, 48)
	f.run()
	f.later(48 * time.Hour)
	clients := f.shopClients()
	clients.Err = integrationsDomain.ErrWooPermissionDenied
	f.run()

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch())
	assert.Equal(t, f.now.Add(6*time.Hour), *r.RecheckDueAt)
	assert.Nil(t, r.RecheckedAt)
}

// A setting changed after the refund was paid moves no due time.
func TestRefundRecheck_theDueTimeIsTheSettingWhenPaid(t *testing.T) {
	f := newRecheckFixture(t, 48)
	f.run()
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundThroughGateway, RecheckAfterHours: 0})

	f.later(48 * time.Hour)
	f.shop.Delete("901")
	f.run()

	assert.Equal(t, omsDomain.CheckDisappeared, f.store.get("r1").CheckOutcome)
}

// A refund matched after a lost answer is read again as well.
func TestRefundRecheck_aRefundMatchedAfterALostAnswerIsDueToo(t *testing.T) {
	f := newRecheckFixture(t, 24)
	f.shop.Mode = woorefundtest.PaysThenTimesOut
	f.run()
	f.later(time.Hour)
	f.run()

	r := f.store.get("r1")
	require.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch())
	require.NotNil(t, r.RecheckDueAt)
	assert.Equal(t, f.now.Add(24*time.Hour), *r.RecheckDueAt)
}

func TestRefundRecheck_boundedPerRun(t *testing.T) {
	f := newRecheckFixture(t, 48, wooDispatchRefund("r1", 545, dispatchStart), wooDispatchRefund("r2", 450, dispatchStart.Add(time.Second)))
	f.run()
	f.later(time.Minute)
	f.run()
	require.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r2").Dispatch())
	f.d.RecheckPerRun = 1

	f.later(48 * time.Hour)
	f.run()
	checked := 0
	for _, id := range []string{"r1", "r2"} {
		if f.store.get(id).RecheckedAt != nil {
			checked++
		}
	}
	assert.Equal(t, 1, checked, "one per run")

	f.run()
	assert.NotNil(t, f.store.get("r1").RecheckedAt)
	assert.NotNil(t, f.store.get("r2").RecheckedAt)
}

// A refund staff changed meanwhile (here: held by another worker) is left
// as it is.
func TestRefundRecheck_aRefundHeldByAnotherWorkerIsLeft(t *testing.T) {
	f := newRecheckFixture(t, 48)
	f.run()
	f.later(48 * time.Hour)
	held := f.now.Add(10 * time.Minute)
	f.store.refunds["r1"].ClaimToken, f.store.refunds["r1"].ClaimedUntil = "other", &held
	f.shop.Delete("901")

	f.run()

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch())
	assert.Equal(t, "other", r.ClaimToken)
}

// A refund paid through a route without a recheck (Stripe through
// CommerceOS's own connection) is never read again.
func TestRefundRecheck_aRouteWithoutRecheckIsNeverReadAgain(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.run()
	assert.Nil(t, f.store.get("r1").RecheckDueAt)
}
