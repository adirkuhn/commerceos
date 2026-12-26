package oms_test

import (
	"context"
	"errors"
	"testing"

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
		outboxRepo, &stubRefundRoutes{route: route, auto: auto, autoErr: autoErr}, refunds)
	_, err := uc.Execute(context.Background(), appoms.CompletePickingInput{SessionID: "session-1", CompletedBy: "user-1"})
	return refunds, salesOrderRepo, outboxRepo, err
}

// WooCommerce is off until the shop switches it on: the refund waits by
// hand with its route remembered, the order is flagged, nothing is sent.
func TestRecordRefund_wooCommerceByDefaultIsByHandWithItsRoute(t *testing.T) {
	refunds, orders, outbox, err := pickOneRefund(t, omsDomain.RefundRouteWooCommerce, nil, nil, 4)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	r := refunds.created[0]
	assert.Equal(t, omsDomain.DispatchByHand, r.DispatchState, "never sent by the job")
	assert.Equal(t, omsDomain.RefundRouteWooCommerce, r.Route, "the route is remembered")
	assert.Equal(t, omsDomain.RefundStateOpen, r.State)
	require.Len(t, orders.updateCalls, 2)
	assert.Equal(t, true, orders.updateCalls[0].Fields["needs_manual_refund_review"], "the order shows a refund to pay by hand")
	created := decodePayload(t, outbox.payloads[0])
	assert.Equal(t, "by_hand", created["data"].(map[string]any)["dispatch_state"])
	assert.Equal(t, "woocommerce", created["data"].(map[string]any)["route"])
}

func TestRecordRefund_wooCommerceSwitchedOnIsPending(t *testing.T) {
	refunds, orders, _, err := pickOneRefund(t, omsDomain.RefundRouteWooCommerce, omsDomain.AutoRefundSettings{omsDomain.RefundRouteWooCommerce: true}, nil, 4)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	assert.Equal(t, omsDomain.DispatchPending, refunds.created[0].DispatchState)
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
	refunds, _, _, err := pickOneRefund(t, omsDomain.RefundRouteWooCommerce, nil, errors.New("db down"), 2)

	require.Error(t, err)
	assert.Empty(t, refunds.created)
}

func TestRefundRouting_withoutSettingsKeepsDefaults(t *testing.T) {
	got, err := appoms.RefundRouting{}.AutoRefundSettings(context.Background())
	require.NoError(t, err)
	assert.True(t, got.Automatic(omsDomain.RefundRouteStripe))
	assert.False(t, got.Automatic(omsDomain.RefundRouteWooCommerce))
}

// The switchable routes are the provider routes' own keys.
func TestAutoRefundRoutes_areTheProviderRoutesKeys(t *testing.T) {
	routes := appoms.PaymentProviderRefundRoutes(nil)
	require.Len(t, routes, 2)
	assert.Equal(t, omsDomain.RefundRouteStripe, routes[0].Key())
	assert.Equal(t, omsDomain.RefundRouteRevolut, routes[1].Key())
}
