package oms_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// Staff sending a refund that waits by hand to WooCommerce themselves,
// through the gateway or recorded only: the refund is made pending with
// the mode chosen, and the refund_dispatch job sends it after reading the
// shop's refunds -- never paid twice.

func (o *syncOutbox) last(subject string) map[string]any {
	o.mu.Lock()
	defer o.mu.Unlock()
	for i := len(o.subjects) - 1; i >= 0; i-- {
		if o.subjects[i] == subject {
			return o.payloads[i]
		}
	}
	return nil
}

// byHandWooFixture: the payment method is set to by hand, and the refund
// waits by hand for it.
func byHandWooFixture(t *testing.T) *wooDispatchFixture {
	r := wooDispatchRefund("r1", 545, dispatchStart)
	r.DispatchState, r.LastError = omsDomain.DispatchByHand, "WooCommerce refunds of mollie_wc_gateway_ideal are set to be paid back by hand"
	f := newWooDispatchFixture(t, r)
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundByHand})
	return f
}

func sendInput(mode omsDomain.RefundSendMode) appoms.SendRefundInput {
	return appoms.SendRefundInput{SalesOrderID: "order-1", RefundID: "r1", Mode: mode}
}

func TestSendRefund_throughTheGatewayOverTheMethodsSetting(t *testing.T) {
	f := byHandWooFixture(t)

	got, err := f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendThroughGateway))

	require.NoError(t, err)
	assert.Equal(t, omsDomain.DispatchPending, got.DispatchState, "the job sends it")
	assert.Equal(t, omsDomain.RefundSendThroughGateway, got.SendMode)
	stored := f.store.get("r1")
	assert.Equal(t, omsDomain.RefundSendThroughGateway, stored.SendMode, "the choice is stored on the refund")
	assert.Empty(t, f.shop.Created(), "nothing sent by the action itself")
	ev := f.outbox.last("oms.sales_order_refund.send_requested")
	require.NotNil(t, ev, "the action raises its event")
	assert.Equal(t, "gateway", ev["data"].(map[string]any)["mode"])
	assert.Equal(t, "woocommerce", ev["data"].(map[string]any)["route"])
	changes := ev["changes"].(map[string]any)
	assert.Contains(t, changes, "dispatch_state")
	assert.Contains(t, changes, "send_mode")

	f.run()

	r := f.store.get("r1")
	require.Len(t, f.shop.Created(), 1, "sent once, although the method is set to by hand")
	assert.True(t, f.shop.Created()[0].PayThroughGateway, "api_refund true")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.DispatchState)
	assert.Equal(t, int64(545), f.shop.MoneyLeft("r1"))
	f.assertShopNeverPaidTwice()
}

func TestSendRefund_recordOnlyIsRecordedThenLeftToStaffToPay(t *testing.T) {
	f := byHandWooFixture(t)

	_, err := f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendRecordOnly))
	require.NoError(t, err)
	f.run()

	r := f.store.get("r1")
	require.Len(t, f.shop.Created(), 1)
	assert.False(t, f.shop.Created()[0].PayThroughGateway, "api_refund false")
	assert.Zero(t, f.shop.MoneyLeft(""), "no money moved")
	assert.Equal(t, omsDomain.DispatchByHand, r.DispatchState, "staff pay the customer")
	assert.Equal(t, "conn-1:901", r.ChannelRefundReference, "the shop's refund is linked")
	assert.Contains(t, r.LastError, "pay the customer yourself")
	assert.ErrorIs(t, r.StaffSendable(f.now), omsDomain.ErrRefundNotSendable, "recorded: never sent again")
	_, err = f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendThroughGateway))
	assert.ErrorIs(t, err, omsDomain.ErrRefundNotSendable)
	assert.Len(t, f.shop.Created(), 1)
}

// The order is older than the method's age limit: staff's choice still sends it.
func TestSendRefund_overTheAgeLimit(t *testing.T) {
	r := wooDispatchRefund("r1", 545, dispatchStart)
	r.DispatchState = omsDomain.DispatchByHand
	f := newWooDispatchFixture(t, r)
	paid := f.now.Add(-400 * 24 * time.Hour)
	f.orders.orders["order-1"].DatePaid = &paid
	age := 30
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundThroughGateway, MaxOrderAgeDays: &age})

	_, err := f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendThroughGateway))
	require.NoError(t, err)
	f.run()

	assert.Len(t, f.shop.Created(), 1)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
}

// Staff paid the customer in the payment provider's dashboard, which
// made a refund in WooCommerce without our id: sending is matched or
// checked by hand, never paid a second time.
func TestSendRefund_aRefundMadeInTheShopMeanwhileIsNeverPaidTwice(t *testing.T) {
	f := byHandWooFixture(t)
	f.shop.AdminRefund("5.45", true)

	_, err := f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendThroughGateway))
	require.NoError(t, err)
	f.run()

	r := f.store.get("r1")
	assert.Empty(t, f.shop.Created(), "nothing sent")
	assert.Equal(t, omsDomain.DispatchCheckByHand, r.DispatchState)
	assert.Equal(t, omsDomain.CheckCandidate, r.CheckOutcome, "staff match it or confirm it is different")
	assert.Equal(t, int64(545), f.shop.MoneyLeft(""))
	f.assertShopNeverPaidTwice()
}

// Our own refund is in the shop already (sent before, the answer lost):
// matched, not sent again.
func TestSendRefund_ourRefundInTheShopAlreadyIsMatched(t *testing.T) {
	f := byHandWooFixture(t)
	_, err := f.shop.CreateOrderRefund(context.Background(), "1234", integrationsDomain.WooRefundInput{Amount: "5.45", OurRefundID: "r1", PayThroughGateway: true})
	require.NoError(t, err)

	_, err = f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendRecordOnly))
	require.NoError(t, err)
	f.run()

	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Len(t, f.shop.Created(), 1, "nothing sent by the job")
	f.assertShopNeverPaidTwice()
}

// A failed refund (the gateway refused) may be recorded in WooCommerce
// instead; a new try.
func TestSendRefund_aFailedRefundIsATry(t *testing.T) {
	r := wooDispatchRefund("r1", 545, dispatchStart)
	r.DispatchState, r.LastError, r.Attempts = omsDomain.DispatchFailed, "refund refused: disputed", 1
	f := newWooDispatchFixture(t, r)

	got, err := f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendRecordOnly))

	require.NoError(t, err)
	assert.Equal(t, 1, got.Retries, "a new try")
	assert.Equal(t, 1, got.Attempts, "attempts kept")
}

func TestSendRefund_refusals(t *testing.T) {
	future := dispatchStart.Add(time.Hour)
	cases := []struct {
		name string
		edit func(*omsDomain.SalesOrderRefund)
		mode omsDomain.RefundSendMode
		id   string
		want error
	}{
		{"mode unknown", func(*omsDomain.SalesOrderRefund) {}, "by_hand", "r1", omsDomain.ErrRefundSendModeUnknown},
		{"mode empty", func(*omsDomain.SalesOrderRefund) {}, "", "r1", omsDomain.ErrRefundSendModeUnknown},
		{"not found", func(*omsDomain.SalesOrderRefund) {}, omsDomain.RefundSendThroughGateway, "nope", omsDomain.ErrSalesOrderRefundNotFound},
		{"pending", func(r *omsDomain.SalesOrderRefund) { r.DispatchState = omsDomain.DispatchPending }, omsDomain.RefundSendThroughGateway, "r1", omsDomain.ErrRefundNotSendable},
		{"being sent", func(r *omsDomain.SalesOrderRefund) { r.ClaimedUntil = &future }, omsDomain.RefundSendThroughGateway, "r1", omsDomain.ErrRefundBeingSent},
		{"recorded in the shop already", func(r *omsDomain.SalesOrderRefund) { r.ChannelRefundReference = "conn-1:901" }, omsDomain.RefundSendThroughGateway, "r1", omsDomain.ErrRefundNotSendable},
		{"not a WooCommerce order", func(r *omsDomain.SalesOrderRefund) { r.Route = "stripe" }, omsDomain.RefundSendThroughGateway, "r1", omsDomain.ErrRefundSendUnsupported},
		{"no route", func(r *omsDomain.SalesOrderRefund) { r.Route = "" }, omsDomain.RefundSendThroughGateway, "r1", omsDomain.ErrRefundSendUnsupported},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := wooDispatchRefund("r1", 545, dispatchStart)
			r.DispatchState = omsDomain.DispatchByHand
			c.edit(&r)
			f := newWooDispatchFixture(t, r)

			_, err := f.d.Send(staffCtx(), appoms.SendRefundInput{SalesOrderID: "order-1", RefundID: c.id, Mode: c.mode})

			assert.ErrorIs(t, err, c.want)
			assert.Equal(t, r.DispatchState, f.store.get("r1").DispatchState, "unchanged")
			assert.Empty(t, f.store.get("r1").SendMode)
			assert.Zero(t, f.outbox.count("oms.sales_order_refund.send_requested"))
		})
	}
}

func TestSendRefund_aSaveThatFailsIsAnError(t *testing.T) {
	f := byHandWooFixture(t)
	f.store.failSave = 1

	_, err := f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendThroughGateway))

	require.Error(t, err)
	assert.False(t, errors.Is(err, omsDomain.ErrRefundNotSendable))
	assert.Equal(t, omsDomain.DispatchByHand, f.store.get("r1").DispatchState)
}

func TestRefundDispatcher_StaffSendModes(t *testing.T) {
	f := byHandWooFixture(t)
	assert.Equal(t, []omsDomain.RefundSendMode{omsDomain.RefundSendThroughGateway, omsDomain.RefundSendRecordOnly},
		f.d.StaffSendModes(f.store.get("r1")))

	pending := f.store.get("r1")
	pending.DispatchState = omsDomain.DispatchPending
	assert.Empty(t, f.d.StaffSendModes(pending))
}

// Staff's choice is used only for the refund it was made for: another
// refund of the order follows the method's setting (by hand).
func TestSendRefund_onlyForThatRefund(t *testing.T) {
	r1 := wooDispatchRefund("r1", 545, dispatchStart)
	r1.DispatchState = omsDomain.DispatchByHand
	r2 := wooDispatchRefund("r2", 500, dispatchStart.Add(time.Second))
	f := newWooDispatchFixture(t, r1, r2)
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundByHand})

	_, err := f.d.Send(staffCtx(), sendInput(omsDomain.RefundSendThroughGateway))
	require.NoError(t, err)
	f.run()
	f.run()

	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Equal(t, omsDomain.DispatchByHand, f.store.get("r2").DispatchState, "the setting still holds for the other")
	assert.Len(t, f.shop.Created(), 1)
}
