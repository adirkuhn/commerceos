package oms_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// modeRoute is a route staff may send a refund through, choosing how.
type modeRoute struct {
	fakeRoute
	modes []omsDomain.RefundSendMode
}

func (m modeRoute) SendModes() []omsDomain.RefundSendMode { return m.modes }

var _ omsDomain.RefundModeRoute = modeRoute{}

func TestRefundSendMode_valid(t *testing.T) {
	assert.True(t, omsDomain.RefundSendThroughGateway.Valid())
	assert.True(t, omsDomain.RefundSendRecordOnly.Valid())
	for _, m := range []omsDomain.RefundSendMode{"", "by_hand", "GATEWAY", "x"} {
		assert.False(t, m.Valid(), "%q", m)
	}
	assert.Equal(t, []omsDomain.RefundSendMode{omsDomain.RefundSendThroughGateway, omsDomain.RefundSendRecordOnly}, omsDomain.RefundSendModes())
}

func TestRefundSendMode_decisionSendsAndSaysWhetherOnlyRecorded(t *testing.T) {
	assert.Equal(t, omsDomain.RefundSendDecision{Send: true}, omsDomain.RefundSendThroughGateway.Decision())
	assert.Equal(t, omsDomain.RefundSendDecision{Send: true, RecordOnly: true}, omsDomain.RefundSendRecordOnly.Decision())
}

func sendableRefund() omsDomain.SalesOrderRefund {
	return omsDomain.SalesOrderRefund{ID: "r1", Route: "woocommerce", State: omsDomain.RefundStateOpen,
		DispatchState: omsDomain.DispatchByHand, AmountMinorUnits: 545, CurrencyCode: "EUR"}
}

// Only a refund nothing went out for, or whose route was read and showed
// nothing, may be sent by staff: never one a route refund is linked to,
// one being sent, pending, paid or dismissed.
func TestSalesOrderRefund_StaffSendable(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Minute)
	cases := []struct {
		name string
		edit func(*omsDomain.SalesOrderRefund)
		want error
	}{
		{"waiting by hand", func(*omsDomain.SalesOrderRefund) {}, nil},
		{"by hand, sent before and the route showed nothing", func(r *omsDomain.SalesOrderRefund) { r.Attempts = 1 }, nil},
		{"failed: the route refused", func(r *omsDomain.SalesOrderRefund) { r.DispatchState = omsDomain.DispatchFailed }, nil},
		{"check by hand, never sent", func(r *omsDomain.SalesOrderRefund) {
			r.DispatchState, r.CheckOutcome = omsDomain.DispatchCheckByHand, omsDomain.CheckNeverSent
		}, nil},
		{"check by hand, the route has none", func(r *omsDomain.SalesOrderRefund) {
			r.DispatchState, r.CheckOutcome = omsDomain.DispatchCheckByHand, omsDomain.CheckNoneFound
		}, nil},
		{"by hand, recorded in the channel already", func(r *omsDomain.SalesOrderRefund) { r.ChannelRefundReference = "conn-1:901" }, omsDomain.ErrRefundNotSendable},
		{"failed with a channel refund linked", func(r *omsDomain.SalesOrderRefund) {
			r.DispatchState, r.ChannelRefundReference = omsDomain.DispatchFailed, "conn-1:901"
		}, omsDomain.ErrRefundNotSendable},
		{"being sent", func(r *omsDomain.SalesOrderRefund) { r.ClaimedUntil = &later }, omsDomain.ErrRefundBeingSent},
		{"pending", func(r *omsDomain.SalesOrderRefund) { r.DispatchState = omsDomain.DispatchPending }, omsDomain.ErrRefundNotSendable},
		{"check by hand, unclear", func(r *omsDomain.SalesOrderRefund) {
			r.DispatchState, r.CheckOutcome = omsDomain.DispatchCheckByHand, omsDomain.CheckUnclear
		}, omsDomain.ErrRefundNotSendable},
		{"check by hand, a candidate", func(r *omsDomain.SalesOrderRefund) {
			r.DispatchState, r.CheckOutcome = omsDomain.DispatchCheckByHand, omsDomain.CheckCandidate
		}, omsDomain.ErrRefundNotSendable},
		{"check by hand, too soon", func(r *omsDomain.SalesOrderRefund) {
			r.DispatchState, r.CheckOutcome = omsDomain.DispatchCheckByHand, omsDomain.CheckTooSoon
		}, omsDomain.ErrRefundNotSendable},
		{"paid", func(r *omsDomain.SalesOrderRefund) {
			r.State, r.DispatchState = omsDomain.RefundStatePaid, omsDomain.DispatchPaidByHand
		}, omsDomain.ErrRefundNotSendable},
		{"dismissed", func(r *omsDomain.SalesOrderRefund) {
			r.State, r.DispatchState = omsDomain.RefundStateDismissed, omsDomain.DispatchNotNeeded
		}, omsDomain.ErrRefundNotSendable},
		{"no route", func(r *omsDomain.SalesOrderRefund) { r.Route = "" }, omsDomain.ErrRefundSendUnsupported},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := sendableRefund()
			c.edit(&r)
			err := r.StaffSendable(now)
			if c.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, c.want)
		})
	}
}

func TestRefundRoutes_StaffSendModesAreTheRoutesWhenTheRefundIsSendable(t *testing.T) {
	now := time.Now()
	modes := []omsDomain.RefundSendMode{omsDomain.RefundSendThroughGateway, omsDomain.RefundSendRecordOnly}
	routes := omsDomain.RefundRoutes{fakeRoute{key: "stripe"}, modeRoute{fakeRoute: fakeRoute{key: "woocommerce"}, modes: modes}}

	assert.Equal(t, modes, routes.StaffSendModes(sendableRefund(), now))

	stripe := sendableRefund()
	stripe.Route = "stripe"
	assert.Empty(t, routes.StaffSendModes(stripe, now), "a route without modes: not offered")

	unknown := sendableRefund()
	unknown.Route = "gone"
	assert.Empty(t, routes.StaffSendModes(unknown, now))

	pending := sendableRefund()
	pending.DispatchState = omsDomain.DispatchPending
	assert.Empty(t, routes.StaffSendModes(pending, now), "not sendable: not offered")
}

func TestRefundRoutes_StaffSendRoute(t *testing.T) {
	modes := []omsDomain.RefundSendMode{omsDomain.RefundSendThroughGateway}
	routes := omsDomain.RefundRoutes{fakeRoute{key: "stripe"}, modeRoute{fakeRoute: fakeRoute{key: "woocommerce"}, modes: modes}}

	r, err := routes.StaffSendRoute("woocommerce", omsDomain.RefundSendThroughGateway)
	assert.NoError(t, err)
	assert.Equal(t, "woocommerce", r.Key())

	_, err = routes.StaffSendRoute("woocommerce", omsDomain.RefundSendRecordOnly)
	assert.ErrorIs(t, err, omsDomain.ErrRefundSendModeUnknown, "a mode the route does not offer")
	_, err = routes.StaffSendRoute("woocommerce", "by_hand")
	assert.ErrorIs(t, err, omsDomain.ErrRefundSendModeUnknown)
	_, err = routes.StaffSendRoute("stripe", omsDomain.RefundSendThroughGateway)
	assert.ErrorIs(t, err, omsDomain.ErrRefundSendUnsupported)
	_, err = routes.StaffSendRoute("", omsDomain.RefundSendThroughGateway)
	assert.ErrorIs(t, err, omsDomain.ErrRefundSendUnsupported)
}

func TestIsRefundDispatchRefusal_notSendableIsAConflict(t *testing.T) {
	assert.True(t, omsDomain.IsRefundDispatchRefusal(omsDomain.ErrRefundNotSendable))
	assert.False(t, omsDomain.IsRefundDispatchRefusal(omsDomain.ErrRefundSendModeUnknown))
	assert.False(t, omsDomain.IsRefundDispatchRefusal(omsDomain.ErrRefundSendUnsupported))
}
