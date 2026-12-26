package channels_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/channels/woorefundtest"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The made-up order of #295: €32.70 paid online in a WooCommerce shop;
// Product B (€5.45: 4.50 + 0.95 VAT at 21%) is refunded.
func refundWooOrder() integrationsDomain.WooOrder {
	return integrationsDomain.WooOrder{
		ID: 1234, Number: "1234", Status: "processing", Currency: "EUR", Total: "32.70", TotalTax: "5.68",
		PaymentMethod: "mollie_wc_gateway_ideal", DatePaid: "2026-12-20T10:00:00",
		LineItems: []integrationsDomain.WooOrderLineItem{
			{ID: 11, Name: "Product A", Quantity: 1, Total: "22.52", TotalTax: "4.73", TaxRateIDs: []int{3}},
			{ID: 12, Name: "Product B", Quantity: 1, Total: "4.50", TotalTax: "0.95", TaxRateIDs: []int{3}},
		},
	}
}

func refundSalesOrder() omsDomain.SalesOrder {
	paid := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	return omsDomain.SalesOrder{ID: "order-1", TenantID: "tenant-1", Status: omsDomain.SalesOrderStatusProcessing,
		CurrencyCode: "EUR", TotalMinorUnits: 3270, PaymentMethod: "mollie_wc_gateway_ideal", DatePaid: &paid}
}

type fakeRefundLines map[string]omsDomain.SalesOrderLineItem

func (f fakeRefundLines) FindByID(_ context.Context, id string) (*omsDomain.SalesOrderLineItem, error) {
	li, ok := f[id]
	if !ok {
		return nil, omsDomain.ErrSalesOrderLineItemNotFound
	}
	return &li, nil
}

type wooRouteFixture struct {
	store   *woorefundtest.Store
	origins *woorefundtest.Origins
	clients *woorefundtest.Clients
	lines   fakeRefundLines
	methods *woorefundtest.Methods
	route   *appchannels.WooRefundRoute
}

func newWooRouteFixture(t *testing.T) *wooRouteFixture {
	store := woorefundtest.NewStore(refundWooOrder())
	f := &wooRouteFixture{
		store: store, origins: woorefundtest.WooOrigin("order-1", "conn-1", "1234"),
		clients: &woorefundtest.Clients{ConnectionID: "conn-1", Store: store},
		lines:   fakeRefundLines{"li-b": {ID: "li-b", SalesOrderID: "order-1", Name: "Product B", Quantity: 1, ChannelLineID: "12"}},
		methods: woorefundtest.AllThroughGateway("mollie_wc_gateway_ideal"),
	}
	f.route = appchannels.NewWooRefundRoute(newMockGormDB(t, 50), f.origins, f.clients, f.lines, f.methods)
	return f
}

func wooRefund(id string, amount int64) omsDomain.SalesOrderRefund {
	li := "li-b"
	return omsDomain.SalesOrderRefund{ID: id, TenantID: "tenant-1", SalesOrderID: "order-1", LineItemID: &li, ItemName: "Product B",
		Quantity: 1, AmountMinorUnits: amount, CurrencyCode: "EUR", Reason: "out of stock", Route: appchannels.WooRefundRouteKey}
}

func wooCtx() context.Context { return tenant.WithTenantID(context.Background(), "tenant-1") }

// Every paid order of a WooCommerce shop has the route, whatever its
// payment method: whether a refund is sent is the method's setting.
func TestWooRefundRoute_refundsPaidWooCommerceOrders(t *testing.T) {
	conn := "conn-1"
	cases := []struct {
		name   string
		method string
		paid   bool
		origin *integrationsDomain.SalesOrderOrigin
		want   bool
	}{
		{"paid online in the shop", "mollie_wc_gateway_ideal", true, nil, true},
		{"bank transfer", "bacs", true, nil, true},
		{"cheque", "cheque", true, nil, true},
		{"cash on delivery", "cod", true, nil, true},
		{"no payment method", "", true, nil, true},
		{"not paid", "mollie_wc_gateway_ideal", false, nil, false},
		{"a manual order", "mollie_wc_gateway_ideal", true, &integrationsDomain.SalesOrderOrigin{SalesOrderID: "order-1", Origin: integrationsDomain.OriginManual}, false},
		{"a Bol order", "mollie_wc_gateway_ideal", true, &integrationsDomain.SalesOrderOrigin{SalesOrderID: "order-1", Origin: integrationsDomain.OriginBol, ConnectionID: &conn, ExternalOrderID: "B1"}, false},
		{"a shop order whose connection was lost", "mollie_wc_gateway_ideal", true, &integrationsDomain.SalesOrderOrigin{SalesOrderID: "order-1", Origin: integrationsDomain.OriginWooCommerce, ExternalOrderID: "1234"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newWooRouteFixture(t)
			if tc.origin != nil {
				f.origins.ByID["order-1"] = *tc.origin
			}
			order := refundSalesOrder()
			order.PaymentMethod = tc.method
			if !tc.paid {
				order.DatePaid = nil
			}

			got, err := f.route.CanRefund(wooCtx(), order)

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestWooRefundRoute_anOrderWithoutOriginHasNoRoute(t *testing.T) {
	f := newWooRouteFixture(t)
	f.origins.ByID = map[string]integrationsDomain.SalesOrderOrigin{}

	got, err := f.route.CanRefund(wooCtx(), refundSalesOrder())

	require.NoError(t, err)
	assert.False(t, got)
}

func TestWooRefundRoute_aFailedLookupIsAnErrorNotNo(t *testing.T) {
	f := newWooRouteFixture(t)
	f.origins.Err = errors.New("db down")

	_, err := f.route.CanRefund(wooCtx(), refundSalesOrder())

	assert.Error(t, err)
}

// An order not paid is decided without a lookup.
func TestWooRefundRoute_anUnpaidOrderNeedsNoLookup(t *testing.T) {
	f := newWooRouteFixture(t)
	order := refundSalesOrder()
	order.DatePaid = nil

	_, err := f.route.CanRefund(wooCtx(), order)

	require.NoError(t, err)
	assert.Zero(t, f.origins.Lookups)
}

// Whether a refund is sent is the setting of the order's payment method:
// by hand by default, for any method.
func TestWooRefundRoute_SendDecisionIsThePaymentMethodsSetting(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	f := newWooRouteFixture(t)
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "bacs", Mode: omsDomain.WooRefundRecordOnly})
	age := 3
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway, MaxOrderAgeDays: &age})
	cases := []struct {
		method string
		send   bool
		record bool
	}{
		{"mollie_wc_gateway_ideal", true, false},
		{"MOLLIE_WC_GATEWAY_IDEAL", true, false},
		{"bacs", true, true},
		{"stripe", false, false},
		{"cod", false, false},
		{"", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.method, func(t *testing.T) {
			order := refundSalesOrder()
			order.PaymentMethod = tc.method
			got, err := f.route.SendDecision(wooCtx(), order, now)
			require.NoError(t, err)
			assert.Equal(t, tc.send, got.Send)
			assert.Equal(t, tc.record, got.RecordOnly)
			if !tc.send {
				assert.NotEmpty(t, got.Reason)
			}
		})
	}
}

func TestWooRefundRoute_SendDecisionUnreadableIsAnError(t *testing.T) {
	f := newWooRouteFixture(t)
	f.methods.Err = errors.New("db down")
	_, err := f.route.SendDecision(wooCtx(), refundSalesOrder(), time.Now())
	assert.Error(t, err)
}

// A refund paid through the gateway is read again the payment method's
// "check again after" later: Revolut deletes the WooCommerce refund when
// it refuses it afterwards. Also for a method staff send by hand.
func TestWooRefundRoute_RecheckAfterIsThePaymentMethodsSetting(t *testing.T) {
	f := newWooRouteFixture(t)
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "revolut_pay", Mode: omsDomain.WooRefundThroughGateway, RecheckAfterHours: 48})
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "revolut_cc", Mode: omsDomain.WooRefundByHand, RecheckAfterHours: 24})
	cases := map[string]time.Duration{"revolut_pay": 48 * time.Hour, "REVOLUT_CC": 24 * time.Hour, "mollie_wc_gateway_ideal": 0, "cod": 0}
	for method, want := range cases {
		order := refundSalesOrder()
		order.PaymentMethod = method
		got, err := f.route.RecheckAfter(wooCtx(), order)
		require.NoError(t, err, method)
		assert.Equal(t, want, got, method)
	}
}

func TestWooRefundRoute_RecheckAfterUnreadableIsAnError(t *testing.T) {
	f := newWooRouteFixture(t)
	f.methods.Err = errors.New("db down")
	_, err := f.route.RecheckAfter(wooCtx(), refundSalesOrder())
	assert.Error(t, err)
}

// Record only: WooCommerce records the refund, the gateway is not asked.
func TestWooRefundRoute_recordOnlyAsksNoGateway(t *testing.T) {
	f := newWooRouteFixture(t)
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundRecordOnly})

	got, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))

	require.NoError(t, err)
	require.Len(t, f.store.Created(), 1)
	assert.False(t, f.store.Created()[0].PayThroughGateway, "api_refund false")
	assert.Equal(t, omsDomain.ChannelRefundRecordedOnly, got.Status)
	assert.Zero(t, f.store.MoneyLeft("r1"), "no money moved")
}

// Set to by hand between the dispatcher's read and the send: nothing sent.
func TestWooRefundRoute_byHandMeanwhileSendsNothing(t *testing.T) {
	f := newWooRouteFixture(t)
	f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundByHand})

	_, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))

	_, refused := omsDomain.RefundRefused(err)
	assert.True(t, refused, "%v", err)
	assert.Empty(t, f.store.Created())
}

// Staff chose how to send this refund: their choice, over the method's
// setting (by hand here), and the setting is not read.
func TestWooRefundRoute_staffsChoiceOverTheMethodsSetting(t *testing.T) {
	for _, tc := range []struct {
		mode    omsDomain.RefundSendMode
		gateway bool
	}{{omsDomain.RefundSendThroughGateway, true}, {omsDomain.RefundSendRecordOnly, false}} {
		t.Run(string(tc.mode), func(t *testing.T) {
			f := newWooRouteFixture(t)
			f.methods.Set(omsDomain.WooRefundMethod{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundByHand})
			f.methods.Err = errors.New("not read for staff's choice")
			r := wooRefund("r1", 545)
			r.SendMode = tc.mode

			_, err := f.route.Refund(wooCtx(), refundSalesOrder(), r)

			require.NoError(t, err)
			require.Len(t, f.store.Created(), 1)
			assert.Equal(t, tc.gateway, f.store.Created()[0].PayThroughGateway)
		})
	}
}

func TestWooRefundRoute_offersBothSendModes(t *testing.T) {
	f := newWooRouteFixture(t)
	assert.Equal(t, []omsDomain.RefundSendMode{omsDomain.RefundSendThroughGateway, omsDomain.RefundSendRecordOnly}, f.route.SendModes())
}

func TestWooRefundRoute_methodUnreadableSendsNothing(t *testing.T) {
	f := newWooRouteFixture(t)
	f.methods.Err = errors.New("db down")

	_, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))

	assert.Error(t, err)
	assert.Empty(t, f.store.Created())
}

func TestWooRefundRoute_readsTheShopsRefundsAndWhatWasPaid(t *testing.T) {
	f := newWooRouteFixture(t)
	_, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))
	require.NoError(t, err)
	adminID := f.store.AdminRefund("3.00", true)
	manualID := f.store.AdminRefund("1.00", false)

	got, err := f.route.ReadRefunds(wooCtx(), refundSalesOrder())

	require.NoError(t, err)
	require.NotNil(t, got.PaidMinorUnits)
	assert.Equal(t, int64(3270), *got.PaidMinorUnits, "the shop's order total")
	assert.Equal(t, "EUR", got.CurrencyCode)
	assert.Equal(t, []omsDomain.ChannelRefund{
		{Reference: "conn-1:901", OurRefundID: "r1", AmountMinorUnits: 545, CurrencyCode: "EUR", Status: omsDomain.ChannelRefundPaid},
		{Reference: "conn-1:" + adminID, AmountMinorUnits: 300, CurrencyCode: "EUR", Status: omsDomain.ChannelRefundPaid},
		{Reference: "conn-1:" + manualID, AmountMinorUnits: 100, CurrencyCode: "EUR", Status: omsDomain.ChannelRefundRecordedOnly},
	}, got.Refunds, "made in the admin: unlinked; a manual one paid nothing")
}

func TestWooRefundRoute_refundsTheAmountWithVATNamingTheLine(t *testing.T) {
	f := newWooRouteFixture(t)

	got, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))

	require.NoError(t, err)
	assert.Equal(t, omsDomain.ChannelRefund{Reference: "conn-1:901", OurRefundID: "r1", AmountMinorUnits: 545, CurrencyCode: "EUR", Status: omsDomain.ChannelRefundPaid}, got)
	require.Len(t, f.store.Created(), 1)
	assert.Equal(t, integrationsDomain.WooRefundInput{
		Amount: "5.45", Reason: "out of stock", OurRefundID: "r1",
		LineItems: []integrationsDomain.WooRefundLine{{LineID: 12, Quantity: 1, RefundTotal: "4.50",
			RefundTax: []integrationsDomain.WooRefundTax{{TaxRateID: 3, Amount: "0.95"}}}},
		PayThroughGateway: true,
	}, f.store.Created()[0], "the method is set to refund through the gateway")
	assert.Equal(t, int64(545), f.store.MoneyLeft("r1"))
}

// Amounts reach the shop exactly, in cents, never through a float.
func TestWooRefundRoute_amountsReachTheShopExactly(t *testing.T) {
	for _, amount := range []int64{1, 10, 205, 100000} {
		t.Run(fmt.Sprint(amount), func(t *testing.T) {
			f := newWooRouteFixture(t)
			r := wooRefund("r1", amount)
			r.LineItemID = nil

			_, err := f.route.Refund(wooCtx(), refundSalesOrder(), r)

			require.NoError(t, err)
			want := map[int64]string{1: "0.01", 10: "0.10", 205: "2.05", 100000: "1000.00"}[amount]
			assert.Equal(t, want, f.store.Created()[0].Amount)
			assert.Empty(t, f.store.Created()[0].LineItems)
		})
	}
}

// The line is named only when it is known for certain; else the refund
// is by amount only, which pays the customer the same.
func TestWooRefundRoute_byAmountOnlyWhenTheLineIsNotCertain(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *wooRouteFixture, r *omsDomain.SalesOrderRefund)
	}{
		{"line imported before Woo line ids were kept", func(f *wooRouteFixture, _ *omsDomain.SalesOrderRefund) {
			f.lines["li-b"] = omsDomain.SalesOrderLineItem{ID: "li-b", Name: "Product B", Quantity: 1}
		}},
		{"line no longer on the Woo order", func(f *wooRouteFixture, _ *omsDomain.SalesOrderRefund) {
			f.store.Order.LineItems = f.store.Order.LineItems[:1]
		}},
		{"line taxed at two rates", func(f *wooRouteFixture, _ *omsDomain.SalesOrderRefund) {
			f.store.Order.LineItems[1].TaxRateIDs = []int{3, 4}
		}},
		{"taxed line without its rate", func(f *wooRouteFixture, _ *omsDomain.SalesOrderRefund) {
			f.store.Order.LineItems[1].TaxRateIDs = nil
		}},
		{"more than the line", func(f *wooRouteFixture, r *omsDomain.SalesOrderRefund) { r.AmountMinorUnits = 546 }},
		{"the Woo order can't be read", func(f *wooRouteFixture, _ *omsDomain.SalesOrderRefund) { f.store.OrderReadFails = 1 }},
		{"no order line", func(_ *wooRouteFixture, r *omsDomain.SalesOrderRefund) { r.LineItemID = nil }},
		{"order line not found", func(f *wooRouteFixture, _ *omsDomain.SalesOrderRefund) { delete(f.lines, "li-b") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newWooRouteFixture(t)
			r := wooRefund("r1", 545)
			tc.setup(f, &r)

			_, err := f.route.Refund(wooCtx(), refundSalesOrder(), r)

			require.NoError(t, err)
			require.Len(t, f.store.Created(), 1, "sent once")
			assert.Empty(t, f.store.Created()[0].LineItems)
		})
	}
}

// A line at 0% VAT names no tax (Woo drops a zero tax entry).
func TestWooRefundRoute_aLineWithoutTaxNamesNoTax(t *testing.T) {
	f := newWooRouteFixture(t)
	f.store.Order.LineItems[1].Total, f.store.Order.LineItems[1].TotalTax = "5.45", "0.00"
	f.store.Order.LineItems[1].TaxRateIDs = nil

	_, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))

	require.NoError(t, err)
	assert.Equal(t, []integrationsDomain.WooRefundLine{{LineID: 12, Quantity: 1, RefundTotal: "5.45"}}, f.store.Created()[0].LineItems)
}

// Part of a line keeps the line's proportion, to the cent: the two parts
// always add up to the amount.
func TestWooRefundRoute_partOfALineSplitsTaxInItsProportion(t *testing.T) {
	f := newWooRouteFixture(t)
	f.store.Order.LineItems[1].Quantity, f.store.Order.LineItems[1].Total, f.store.Order.LineItems[1].TotalTax = 3, "9.00", "0.81"

	_, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 327)) // 1 of 3 at 9% VAT, 9.81 / 3

	require.NoError(t, err)
	assert.Equal(t, []integrationsDomain.WooRefundLine{{LineID: 12, Quantity: 1, RefundTotal: "3.00",
		RefundTax: []integrationsDomain.WooRefundTax{{TaxRateID: 3, Amount: "0.27"}}}}, f.store.Created()[0].LineItems)
}

func TestWooRefundRoute_aClearRefusalStaysClear(t *testing.T) {
	f := newWooRouteFixture(t)
	f.store.Mode = woorefundtest.Refuses

	_, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))

	reason, refused := omsDomain.RefundRefused(err)
	assert.True(t, refused)
	assert.Contains(t, reason, "disputed")
}

func TestWooRefundRoute_noClearAnswerIsUnclear(t *testing.T) {
	f := newWooRouteFixture(t)
	f.store.Mode = woorefundtest.PaysThenTimesOut

	_, err := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))

	require.Error(t, err)
	_, refused := omsDomain.RefundRefused(err)
	assert.False(t, refused, "the gateway may have paid")
}

func TestWooRefundRoute_aLostConnectionOrRejectedKeyIsAClearRefusal(t *testing.T) {
	cases := map[string]func(f *wooRouteFixture){
		"connection gone": func(f *wooRouteFixture) { f.clients.ConnectionID = "conn-2" },
		"no longer a shop order": func(f *wooRouteFixture) {
			f.origins.ByID["order-1"] = integrationsDomain.SalesOrderOrigin{SalesOrderID: "order-1", Origin: integrationsDomain.OriginManual}
		},
		"key rejected": func(f *wooRouteFixture) {
			f.clients.Err = fmt.Errorf("wooConnectionClients: %w", integrationsDomain.ErrWooAuthRejected)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f := newWooRouteFixture(t)
			setup(f)

			_, readErr := f.route.ReadRefunds(wooCtx(), refundSalesOrder())
			_, sendErr := f.route.Refund(wooCtx(), refundSalesOrder(), wooRefund("r1", 545))

			_, readRefused := omsDomain.RefundRefused(readErr)
			_, sendRefused := omsDomain.RefundRefused(sendErr)
			assert.True(t, readRefused, "%v", readErr)
			assert.True(t, sendRefused, "%v", sendErr)
			assert.Empty(t, f.store.Created(), "nothing sent")
		})
	}
}

// The route's key is the WooCommerce route the refunds keep.
func TestWooRefundRoute_keyIsTheWooCommerceRoute(t *testing.T) {
	assert.Equal(t, omsDomain.RefundRouteWooCommerce, appchannels.WooRefundRouteKey)
}
