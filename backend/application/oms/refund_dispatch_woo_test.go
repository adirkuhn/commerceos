package oms_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/channels/woorefundtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// The refund_dispatch job with the real WooCommerce route, against a fake
// shop that keeps its own record of the money that left it: the made-up
// order of #295, €32.70 paid online in the shop.

type wooRouteLines map[string]omsDomain.SalesOrderLineItem

func (l wooRouteLines) FindByID(_ context.Context, id string) (*omsDomain.SalesOrderLineItem, error) {
	li, ok := l[id]
	if !ok {
		return nil, omsDomain.ErrSalesOrderLineItemNotFound
	}
	return &li, nil
}

type wooDispatchFixture struct {
	*dispatchFixture
	shop    *woorefundtest.Store
	methods *woorefundtest.Methods
	clients *woorefundtest.Clients
}

func (f *wooDispatchFixture) shopClients() *woorefundtest.Clients { return f.clients }

func wooDispatchRefund(id string, amount int64, createdAt time.Time) omsDomain.SalesOrderRefund {
	r := dispatchRefund(id, amount, createdAt)
	r.Route = appchannels.WooRefundRouteKey
	return r
}

func newWooDispatchFixture(t *testing.T, refunds ...omsDomain.SalesOrderRefund) *wooDispatchFixture {
	f := newDispatchFixture(t, refunds...)
	paid := dispatchStart.Add(-24 * time.Hour)
	order := f.orders.orders["order-1"]
	order.PaymentProvider, order.PaymentExternalID = "", ""
	order.PaymentMethod, order.DatePaid = "mollie_wc_gateway_ideal", &paid

	shop := woorefundtest.NewStore(integrationsDomain.WooOrder{
		ID: 1234, Status: "processing", Currency: "EUR", Total: "32.70", PaymentMethod: "mollie_wc_gateway_ideal", DatePaid: "2026-12-25T09:00:00",
		LineItems: []integrationsDomain.WooOrderLineItem{
			{ID: 11, Name: "Product A", Quantity: 1, Total: "22.52", TotalTax: "4.73", TaxRateIDs: []int{3}},
			{ID: 12, Name: "Product B", Quantity: 1, Total: "4.50", TotalTax: "0.95", TaxRateIDs: []int{3}},
		},
	})
	methods := woorefundtest.AllThroughGateway("mollie_wc_gateway_ideal")
	clients := &woorefundtest.Clients{ConnectionID: "conn-1", Store: shop}
	route := appchannels.NewWooRefundRoute(newMockGormDBN(t, 400), woorefundtest.WooOrigin("order-1", "conn-1", "1234"),
		clients,
		wooRouteLines{"li-b": {ID: "li-b", SalesOrderID: "order-1", Name: "Product B", Quantity: 1, ChannelLineID: "12"}}, methods)
	f.d = appoms.NewRefundDispatcher(appoms.RefundDispatchDeps{
		DB: newMockGormDBN(t, 400), Refunds: f.store, Orders: f.orders, LineItems: fakeLineItems{}, Outbox: f.outbox,
		Routes: append(appoms.PaymentProviderRefundRoutes(nil), route),
	}).WithClock(func() time.Time { return f.now })
	return &wooDispatchFixture{dispatchFixture: f, shop: shop, methods: methods, clients: clients}
}

// assertShopNeverPaidTwice: what left the shop is never more than the
// customer paid, each refund was paid at most once, and a refund paid
// automatically is money that left the shop.
func (f *wooDispatchFixture) assertShopNeverPaidTwice() {
	f.t.Helper()
	assert.LessOrEqual(f.t, f.shop.MoneyLeft(""), int64(3270), "never more than was paid")
	for id := range f.store.refunds {
		r := f.store.get(id)
		left := f.shop.MoneyLeft(id)
		assert.LessOrEqual(f.t, left, r.AmountMinorUnits, "refund %s paid at most once", id)
		if r.Dispatch() == omsDomain.DispatchPaidAutomatically {
			assert.Equal(f.t, r.AmountMinorUnits, left, "refund %s paid automatically is money that left the shop", id)
		}
	}
}

// Core case 1, through WooCommerce.
func TestWooRefundDispatch_happyFlow(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))

	f.run()

	r := f.store.get("r1")
	require.Len(t, f.shop.Created(), 1, "one refund sent")
	sent := f.shop.Created()[0]
	assert.Equal(t, "5.45", sent.Amount)
	assert.Equal(t, "r1", sent.OurRefundID, "our reference goes along")
	assert.True(t, sent.PayThroughGateway, "the method is set to refund through the gateway: api_refund true")
	assert.Equal(t, []integrationsDomain.WooRefundLine{{LineID: 12, Quantity: 1, RefundTotal: "4.50",
		RefundTax: []integrationsDomain.WooRefundTax{{TaxRateID: 3, Amount: "0.95"}}}}, sent.LineItems)
	assert.Equal(t, int64(545), f.shop.MoneyLeft("r1"), "the shop paid 5.45 once")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.DispatchState)
	assert.Equal(t, omsDomain.RefundStatePaid, r.State)
	assert.Equal(t, "conn-1:901", r.ChannelRefundReference, "with the shop's reference")
	assert.Equal(t, omsDomain.SalesOrderStatusPartiallyRefunded, f.orders.orders["order-1"].Status, "27.25 is left to refund")
	assert.Equal(t, 1, f.outbox.count("payments.refund.issued"))
	f.assertShopNeverPaidTwice()
}

// Core case 2: a refund made in WooCommerce's admin lowers what is left;
// the shop is not called.
func TestWooRefundDispatch_neverMoreThanIsLeftIncludingARefundMadeInTheShopsAdmin(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.shop.AdminRefund("30.00", true)

	f.run()

	r := f.store.get("r1")
	assert.Empty(t, f.shop.Created(), "the shop is not called")
	assert.Equal(t, omsDomain.DispatchFailed, r.DispatchState)
	assert.Contains(t, r.LastError, "2.70 EUR", "shows what is left")
	assert.Equal(t, int64(3000), f.shop.MoneyLeft(""))
	f.assertShopNeverPaidTwice()
}

// The whole order refunded in WooCommerce while an item refund waits: the
// item is not paid on top.
func TestWooRefundDispatch_anOrderRefundedInFullInTheShopIsNotPaidOnTop(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.shop.AdminRefund("32.70", true)

	f.run()

	assert.Empty(t, f.shop.Created())
	assert.Equal(t, omsDomain.DispatchFailed, f.store.get("r1").DispatchState)
	f.assertShopNeverPaidTwice()
}

// A timeout after WooCommerce did pay ends as paid automatically after
// checking, with exactly one refund in WooCommerce: matched by our
// reference in its meta, not sent again.
func TestWooRefundDispatch_aTimeoutAfterTheShopPaidIsMatchedByOurReference(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.shop.Mode = woorefundtest.PaysThenTimesOut

	f.run()
	r := f.store.get("r1")
	require.Equal(t, omsDomain.DispatchCheckByHand, r.DispatchState, "unclear: not simply sent again")
	assert.Equal(t, omsDomain.CheckUnclear, r.CheckOutcome)
	assert.Zero(t, f.outbox.count("payments.refund.issued"))

	f.shop.Mode = woorefundtest.Pays
	f.later(16 * time.Minute)
	f.run() // the job reads unclear ones again

	r = f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.DispatchState)
	assert.Len(t, f.shop.Created(), 1, "sent once")
	assert.Len(t, f.shop.Refunds(), 1, "exactly one refund in WooCommerce")
	assert.Equal(t, "conn-1:901", r.ChannelRefundReference)
	assert.Equal(t, int64(545), f.shop.MoneyLeft(""))
	f.assertShopNeverPaidTwice()
}

// Restored from an older backup: the refund looks pending, but the shop
// paid it already. The read before the first send finds it.
func TestWooRefundDispatch_aRefundTheShopPaidAlreadyIsMatchedBeforeTheFirstSend(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	_, err := f.shop.CreateOrderRefund(context.Background(), "1234", integrationsDomain.WooRefundInput{Amount: "5.45", OurRefundID: "r1", PayThroughGateway: true})
	require.NoError(t, err)

	f.run()

	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Len(t, f.shop.Created(), 1, "nothing sent by the job")
	f.assertShopNeverPaidTwice()
}

// A gateway that refuses gives "failed" with its reason; no retry by itself.
func TestWooRefundDispatch_aGatewayThatRefusesFails(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.shop.Mode = woorefundtest.Refuses

	f.run()
	f.later(time.Hour)
	f.run()

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchFailed, r.DispatchState)
	assert.Contains(t, r.LastError, "disputed")
	assert.Len(t, f.shop.Created(), 1, "not retried by itself")
	assert.Zero(t, f.shop.MoneyLeft(""))
}

// A "manual" refund in WooCommerce only notes it: never paid automatically.
func TestWooRefundDispatch_aManualRefundInTheShopIsNeverPaidAutomatically(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.shop.Mode = woorefundtest.RecordsOnly

	f.run()

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchCheckByHand, r.DispatchState)
	assert.Equal(t, omsDomain.CheckNotPaid, r.CheckOutcome)
	assert.Zero(t, f.shop.MoneyLeft(""))
}

// Two separate refunds of the same amount on one order are both paid, once
// each.
func TestWooRefundDispatch_twoRefundsOfTheSameAmountArePaidOnceEach(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart), wooDispatchRefund("r2", 545, dispatchStart.Add(time.Second)))

	f.run()
	f.run()

	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r2").DispatchState)
	assert.Equal(t, int64(545), f.shop.MoneyLeft("r1"))
	assert.Equal(t, int64(545), f.shop.MoneyLeft("r2"))
	assert.Len(t, f.shop.Created(), 2)
	f.assertShopNeverPaidTwice()
}

// The shop can't be read: nothing is sent, the refund waits.
func TestWooRefundDispatch_anUnreachableShopSendsNothing(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.shop.ReadFails = 100

	f.run()

	assert.Empty(t, f.shop.Created())
	assert.Equal(t, omsDomain.DispatchPending, f.store.get("r1").DispatchState)
}

// An order paid by bank transfer in the shop has the WooCommerce route
// like any other: its setting (by hand by default) decides what is sent.
func TestWooRefundDispatch_bankTransferHasTheRouteToo(t *testing.T) {
	f := newWooDispatchFixture(t)
	f.orders.orders["order-1"].PaymentMethod = "bacs"

	key, err := omsDomain.RefundRoutes{appchannels.NewWooRefundRoute(newMockGormDBN(t, 1), woorefundtest.WooOrigin("order-1", "conn-1", "1234"),
		&woorefundtest.Clients{ConnectionID: "conn-1", Store: f.shop}, wooRouteLines{}, f.methods)}.RouteKeyFor(staffCtx(), *f.orders.orders["order-1"])

	require.NoError(t, err)
	assert.Equal(t, appchannels.WooRefundRouteKey, key)
}

// Record only: WooCommerce records the refund without moving money, as the
// shop asked; the refund is left to staff to pay, the shop's refund linked
// -- never "check by hand", never sent again.
func TestWooRefundDispatch_recordOnlyIsRecordedThenLeftToStaffToPay(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundRecordOnly})

	f.run()
	f.later(time.Hour)
	f.run()

	r := f.store.get("r1")
	require.Len(t, f.shop.Created(), 1, "recorded once")
	assert.False(t, f.shop.Created()[0].PayThroughGateway, "api_refund false")
	assert.Zero(t, f.shop.MoneyLeft(""), "no money moved")
	assert.Equal(t, omsDomain.DispatchByHand, r.DispatchState, "staff pay the customer")
	assert.Equal(t, omsDomain.RefundStateOpen, r.State)
	assert.Equal(t, omsDomain.CheckNone, r.CheckOutcome)
	assert.Equal(t, "conn-1:901", r.ChannelRefundReference, "the shop's refund is linked")
	assert.Contains(t, r.LastError, "pay the customer yourself")
	assert.False(t, r.CanTryAgain(), "never sent again")
	assert.Equal(t, 1, f.outbox.count("oms.sales_order_refund.handed_to_staff"))
	assert.Zero(t, f.outbox.count("payments.refund.issued"))
	assert.Equal(t, true, f.orders.orders["order-1"].NeedsManualRefundReview, "the order shows a refund to pay by hand")
}

// The method was set to by hand after the refund was recorded: read again
// right before sending, nothing is sent, the refund waits by hand (not
// failed), saying why.
func TestWooRefundDispatch_setToByHandSinceSendsNothing(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundByHand})

	f.run()

	r := f.store.get("r1")
	assert.Empty(t, f.shop.Created(), "nothing sent")
	assert.Equal(t, omsDomain.DispatchByHand, r.DispatchState)
	assert.Contains(t, r.LastError, "by hand")
	assert.Zero(t, r.Attempts)
	assert.Equal(t, 1, f.outbox.count("oms.sales_order_refund.handed_to_staff"))
	assert.Zero(t, f.outbox.count("oms.sales_order_refund.failed"))
}

// The order was paid longer ago than the method's age limit: nothing sent.
func TestWooRefundDispatch_anOrderOlderThanTheLimitSendsNothing(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	paid := f.now.Add(-40 * 24 * time.Hour)
	f.orders.orders["order-1"].DatePaid = &paid
	age := 30
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundThroughGateway, MaxOrderAgeDays: &age})

	f.run()

	r := f.store.get("r1")
	assert.Empty(t, f.shop.Created(), "nothing sent")
	assert.Equal(t, omsDomain.DispatchByHand, r.DispatchState)
	assert.Contains(t, r.LastError, "30 days")
}

// Sent before (WooCommerce paid it, the answer was lost), then the method
// was set to by hand: the shop's refund is matched, never handed to staff
// to pay a second time.
func TestWooRefundDispatch_byHandNowStillMatchesARefundTheShopPaid(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	_, err := f.shop.CreateOrderRefund(context.Background(), "1234", integrationsDomain.WooRefundInput{Amount: "5.45", OurRefundID: "r1", PayThroughGateway: true})
	require.NoError(t, err)
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundByHand})

	f.run()

	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Len(t, f.shop.Created(), 1, "nothing sent by the job")
	f.assertShopNeverPaidTwice()
}

// The setting can't be read: nothing is sent, the refund waits.
func TestWooRefundDispatch_anUnreadableSettingSendsNothing(t *testing.T) {
	f := newWooDispatchFixture(t, wooDispatchRefund("r1", 545, dispatchStart))
	f.methods.Err = errors.New("db down")

	f.run()

	r := f.store.get("r1")
	assert.Empty(t, f.shop.Created())
	assert.Equal(t, omsDomain.DispatchPending, r.DispatchState)
	assert.NotNil(t, r.NotBefore)
	assert.Contains(t, r.LastError, "nothing sent")
}
