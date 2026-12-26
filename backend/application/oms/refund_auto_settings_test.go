package oms_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// pickOneRefund finishes picking an order paid through route with one unit
// of its one line refunded, the shop's automatic-refund switches being
// auto. The stub route answers route for any order with a payment
// provider, so the order carries one.
func pickOneRefund(t *testing.T, route string, auto omsDomain.AutoRefundSettings, autoErr error, txns int) (*stubSalesOrderRefundRepo, *stubSalesOrderRepo, *stubOutboxRepo, error) {
	t.Helper()
	return pickOneRefundWith(t, route, &stubRefundRoutes{route: route, auto: auto, autoErr: autoErr}, txns)
}

func pickOneRefundWith(t *testing.T, route string, routes *stubRefundRoutes, txns int) (*stubSalesOrderRefundRepo, *stubSalesOrderRepo, *stubOutboxRepo, error) {
	t.Helper()
	db := newMockGormDBN(t, txns)
	sessionRepo := &stubPickingSessionRepo{findByIDResult: &omsDomain.PickingSession{ID: "session-1", SalesOrderID: "order-1", Status: omsDomain.PickingSessionStatusInProgress}}
	salesOrderRepo := &stubSalesOrderRepo{findByIDResult: &omsDomain.SalesOrder{
		ID: "order-1", WarehouseID: "warehouse-1", PaymentProvider: route, CurrencyCode: "EUR",
	}}
	lineItemRepo := &stubSalesOrderLineItemRepo{listBySalesOrder: []omsDomain.SalesOrderLineItem{
		{ID: "li-1", SKUID: strPtr("sku-1"), Name: "Widget", Quantity: 1, PriceMinorUnits: 500, TotalMinorUnits: 500, TotalTaxMinorUnits: 45},
	}}
	scanRepo := &stubPickScanRepo{listBySession: []omsDomain.PickScan{
		{ID: "scan-1", LineItemID: strPtr("li-1"), SKUID: "sku-1", ActionType: omsDomain.PickScanActionRefund, Quantity: 1, Reason: "out of stock"},
	}}
	outboxRepo := &stubOutboxRepo{}
	refunds := &stubSalesOrderRefundRepo{}
	uc := appoms.NewCompletePickingUseCase(db, sessionRepo, salesOrderRepo, lineItemRepo, &stubSalesOrderLineItemStockMovementRepo{}, scanRepo,
		&stubAddLineItemForPickCompletion{}, &stubRecordMovement{}, &stubReverseMovement{}, &stubStockAvailabilityChecker{}, &stubSKUFinderForShortfall{},
		outboxRepo, routes, refunds)
	_, err := uc.Execute(context.Background(), appoms.CompletePickingInput{SessionID: "session-1", CompletedBy: "user-1"})
	return refunds, salesOrderRepo, outboxRepo, err
}

// A route that decides per order (WooCommerce, per payment method) says
// by hand: the refund waits by hand with its route and the reason
// remembered, the order is flagged, nothing is sent.
func TestRecordRefund_byHandFromTheRoutesPolicyKeepsRouteAndReason(t *testing.T) {
	routes := &stubRefundRoutes{route: omsDomain.RefundRouteWooCommerce,
		start: &omsDomain.RefundStart{State: omsDomain.DispatchByHand, Note: "WooCommerce refunds of bacs are set to be paid back by hand"}}
	refunds, orders, outbox, err := pickOneRefundWith(t, omsDomain.RefundRouteWooCommerce, routes, 4)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	r := refunds.created[0]
	assert.Equal(t, omsDomain.DispatchByHand, r.DispatchState, "never sent by the job")
	assert.Equal(t, omsDomain.RefundRouteWooCommerce, r.Route, "the route is remembered")
	assert.Equal(t, "WooCommerce refunds of bacs are set to be paid back by hand", r.LastError, "why it waits by hand")
	assert.Equal(t, omsDomain.RefundStateOpen, r.State)
	require.Len(t, orders.updateCalls, 2)
	assert.Equal(t, true, orders.updateCalls[0].Fields["needs_manual_refund_review"], "the order shows a refund to pay by hand")
	created := decodePayload(t, outbox.payloads[0])
	assert.Equal(t, "by_hand", created["data"].(map[string]any)["dispatch_state"])
	assert.Equal(t, "woocommerce", created["data"].(map[string]any)["route"])
	assert.Equal(t, "WooCommerce refunds of bacs are set to be paid back by hand", created["data"].(map[string]any)["by_hand_reason"])
}

func TestRecordRefund_pendingFromTheRoutesPolicy(t *testing.T) {
	routes := &stubRefundRoutes{route: omsDomain.RefundRouteWooCommerce, start: &omsDomain.RefundStart{State: omsDomain.DispatchPending}}
	refunds, orders, _, err := pickOneRefundWith(t, omsDomain.RefundRouteWooCommerce, routes, 4)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	assert.Equal(t, omsDomain.DispatchPending, refunds.created[0].DispatchState)
	assert.Empty(t, refunds.created[0].LastError)
	require.Len(t, orders.updateCalls, 1, "not flagged for a manual refund: the job pays it")
}

func TestRecordRefund_stripeSwitchedOffIsByHand(t *testing.T) {
	refunds, _, _, err := pickOneRefund(t, omsDomain.RefundRouteStripe, omsDomain.AutoRefundSettings{omsDomain.RefundRouteStripe: false}, nil, 4)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	assert.Equal(t, omsDomain.DispatchByHand, refunds.created[0].DispatchState)
	assert.Equal(t, omsDomain.RefundRouteStripe, refunds.created[0].Route)
}

// The switches can't be read: nothing is recorded on a guess (by hand or
// sent), and finishing can be tried again.
func TestRecordRefund_settingsUnreadableRecordsNothing(t *testing.T) {
	refunds, _, _, err := pickOneRefund(t, omsDomain.RefundRouteStripe, nil, errors.New("db down"), 2)

	require.Error(t, err)
	assert.Empty(t, refunds.created)
}

func TestRefundRouting_withoutSettingsKeepsDefaults(t *testing.T) {
	got, err := appoms.RefundRouting{}.AutoRefundSettings(context.Background())
	require.NoError(t, err)
	assert.True(t, got.Automatic(omsDomain.RefundRouteStripe))
	assert.False(t, got.Automatic(omsDomain.RefundRouteWooCommerce))
}

// policyRoute is a route that decides per order.
type policyRoute struct {
	omsDomain.RefundRoute
	decision omsDomain.RefundSendDecision
	err      error
	gotNow   time.Time
}

func (p *policyRoute) Key() string { return "shop" }
func (p *policyRoute) SendDecision(_ context.Context, _ omsDomain.SalesOrder, now time.Time) (omsDomain.RefundSendDecision, error) {
	p.gotNow = now
	return p.decision, p.err
}

type settingsGetter struct {
	s   omsDomain.AutoRefundSettings
	err error
}

func (g settingsGetter) Get(context.Context) (omsDomain.AutoRefundSettings, error) { return g.s, g.err }

func TestRefundRouting_StartDispatch(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	order := omsDomain.SalesOrder{ID: "order-1"}

	t.Run("no route: by hand, nothing read", func(t *testing.T) {
		got, err := appoms.RefundRouting{Settings: settingsGetter{err: errors.New("never read")}}.StartDispatch(ctx, order, "")
		require.NoError(t, err)
		assert.Equal(t, omsDomain.RefundStart{State: omsDomain.DispatchByHand}, got)
	})
	t.Run("the route's policy says send", func(t *testing.T) {
		p := &policyRoute{decision: omsDomain.RefundSendDecision{Send: true}}
		got, err := appoms.RefundRouting{Routes: omsDomain.RefundRoutes{p}, Settings: settingsGetter{err: errors.New("never read")}, Now: clock}.StartDispatch(ctx, order, "shop")
		require.NoError(t, err)
		assert.Equal(t, omsDomain.RefundStart{State: omsDomain.DispatchPending}, got)
		assert.Equal(t, now, p.gotNow)
	})
	t.Run("the route's policy says by hand, with why", func(t *testing.T) {
		p := &policyRoute{decision: omsDomain.RefundSendDecision{Reason: "too old"}}
		got, err := appoms.RefundRouting{Routes: omsDomain.RefundRoutes{p}, Now: clock}.StartDispatch(ctx, order, "shop")
		require.NoError(t, err)
		assert.Equal(t, omsDomain.RefundStart{State: omsDomain.DispatchByHand, Note: "too old"}, got)
	})
	t.Run("the route's policy can't be read", func(t *testing.T) {
		p := &policyRoute{err: errors.New("db down")}
		_, err := appoms.RefundRouting{Routes: omsDomain.RefundRoutes{p}}.StartDispatch(ctx, order, "shop")
		require.Error(t, err)
	})
	t.Run("a switchable route follows the shop's switch", func(t *testing.T) {
		routes := appoms.PaymentProviderRefundRoutes(nil)
		got, err := appoms.RefundRouting{Routes: routes, Settings: settingsGetter{s: omsDomain.AutoRefundSettings{omsDomain.RefundRouteStripe: false}}}.StartDispatch(ctx, order, omsDomain.RefundRouteStripe)
		require.NoError(t, err)
		assert.Equal(t, omsDomain.DispatchByHand, got.State)
		got, err = appoms.RefundRouting{Routes: routes}.StartDispatch(ctx, order, omsDomain.RefundRouteRevolut)
		require.NoError(t, err)
		assert.Equal(t, omsDomain.DispatchPending, got.State)
	})
	t.Run("the switches can't be read", func(t *testing.T) {
		_, err := appoms.RefundRouting{Settings: settingsGetter{err: errors.New("db down")}}.StartDispatch(ctx, order, omsDomain.RefundRouteStripe)
		require.Error(t, err)
	})
}

// The switchable routes are the provider routes' own keys.
func TestAutoRefundRoutes_areTheProviderRoutesKeys(t *testing.T) {
	routes := appoms.PaymentProviderRefundRoutes(nil)
	require.Len(t, routes, 2)
	assert.Equal(t, omsDomain.RefundRouteStripe, routes[0].Key())
	assert.Equal(t, omsDomain.RefundRouteRevolut, routes[1].Key())
}
