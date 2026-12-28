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

// #335: 3 × a 3.47 item refunded (10.41), 1 × a 7.99 item added while
// picking: the customer is paid back 2.42, the invoice still credits the
// 10.41 of goods.
func settlementPicking(t *testing.T, addedPrice int64, scans ...omsDomain.PickScan) (*stubSalesOrderRefundRepo, *stubSalesOrderLineItemRepo, *stubOutboxRepo, error) {
	t.Helper()
	db := newMockGormDBN(t, 12)
	sessionRepo := &stubPickingSessionRepo{findByIDResult: &omsDomain.PickingSession{ID: "session-1", SalesOrderID: "order-1", Status: omsDomain.PickingSessionStatusInProgress}}
	salesOrderRepo := &stubSalesOrderRepo{findByIDResult: &omsDomain.SalesOrder{
		ID: "order-1", WarehouseID: "warehouse-1", PaymentProvider: "stripe", PaymentExternalID: "cs_123", CurrencyCode: "EUR",
	}}
	lineItemRepo := &stubSalesOrderLineItemRepo{listBySalesOrder: []omsDomain.SalesOrderLineItem{
		{ID: "li-1", SKUID: strPtr("sku-1"), Name: "Pão de queijo", Quantity: 3, PriceMinorUnits: 347, TotalMinorUnits: 1041, TotalIncludesTax: true},
	}}
	price := addedPrice
	all := append([]omsDomain.PickScan{
		{ID: "scan-1", LineItemID: strPtr("li-1"), SKUID: "sku-1", ActionType: omsDomain.PickScanActionRefund, Quantity: 3, Reason: "out of stock", ScannedAt: time.Unix(1, 0)},
		{ID: "scan-2", SKUID: "sku-new", ActionType: omsDomain.PickScanActionNewItem, Quantity: 1, PriceMinorUnits: &price, ScannedAt: time.Unix(2, 0)},
	}, scans...)
	scanRepo := &stubPickScanRepo{listBySession: all}
	outboxRepo := &stubOutboxRepo{}
	refunds := &stubSalesOrderRefundRepo{}
	uc := appoms.NewCompletePickingUseCase(db, sessionRepo, salesOrderRepo, lineItemRepo, &stubSalesOrderLineItemStockMovementRepo{}, scanRepo, &stubAddLineItemForPickCompletion{}, &stubRecordMovement{}, &stubReverseMovement{}, &stubStockAvailabilityChecker{}, &stubSKUFinderForShortfall{}, outboxRepo, &stubRefundRoutes{route: "stripe"}, refunds)
	_, err := uc.Execute(context.Background(), appoms.CompletePickingInput{SessionID: "session-1", CompletedBy: "user-1"})
	return refunds, lineItemRepo, outboxRepo, err
}

func TestCompletePicking_addedItemComesOffTheRefund(t *testing.T) {
	refunds, lineItemRepo, outboxRepo, err := settlementPicking(t, 799)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	r := refunds.created[0]
	assert.Equal(t, int64(242), r.AmountMinorUnits, "10.41 refunded less the 7.99 added")
	assert.Equal(t, int64(1041), r.GoodsMinorUnits, "the invoice credits all three items")
	assert.Equal(t, omsDomain.DispatchPending, r.DispatchState, "the rest is still sent through its route")
	assert.Equal(t, int64(1041), lineItemRepo.updateCalls[0].Fields["refunded_amount_minor_units"], "the line gives back its goods")
	created := decodePayload(t, outboxRepo.payloads[0])["data"].(map[string]any)
	assert.Equal(t, float64(242), created["amount_minor_units"])
	assert.Equal(t, float64(1041), created["goods_minor_units"])
}

func TestCompletePicking_addedItemsCostingAsMuchSettleTheRefund(t *testing.T) {
	refunds, _, _, err := settlementPicking(t, 1041)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	r := refunds.created[0]
	assert.Equal(t, int64(0), r.AmountMinorUnits, "nothing is paid back")
	assert.Equal(t, int64(1041), r.GoodsMinorUnits)
	assert.Equal(t, omsDomain.RefundStatePaid, r.State, "nothing is left to pay")
	assert.Equal(t, omsDomain.DispatchSettled, r.DispatchState, "never sent to its route")
	require.NotNil(t, r.PaidOn)
}

func TestCompletePicking_addedItemsCostingMoreLeaveNothingToSend(t *testing.T) {
	refunds, _, _, err := settlementPicking(t, 1500)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	assert.Equal(t, int64(0), refunds.created[0].AmountMinorUnits)
	assert.Equal(t, omsDomain.DispatchSettled, refunds.created[0].DispatchState)
}

func TestCompletePicking_freeItemLeavesTheRefundWhole(t *testing.T) {
	refunds, _, _, err := settlementPicking(t, 0)

	require.NoError(t, err)
	require.Len(t, refunds.created, 1)
	assert.Equal(t, int64(1041), refunds.created[0].AmountMinorUnits)
}

func TestCompletePicking_aPricingFailureStopsBeforeAnyRefund(t *testing.T) {
	db := newMockGormDBN(t, 6)
	sessionRepo, salesOrderRepo := completablePickingFixtures()
	lineItemRepo := &stubSalesOrderLineItemRepo{listBySalesOrder: []omsDomain.SalesOrderLineItem{
		{ID: "li-1", SKUID: strPtr("sku-1"), Name: "Widget", Quantity: 1, TotalMinorUnits: 500, TotalIncludesTax: true},
	}}
	price := int64(100)
	scanRepo := &stubPickScanRepo{listBySession: []omsDomain.PickScan{
		{ID: "scan-1", LineItemID: strPtr("li-1"), SKUID: "sku-1", ActionType: omsDomain.PickScanActionRefund, Quantity: 1},
		{ID: "scan-2", SKUID: "sku-new", ActionType: omsDomain.PickScanActionNewItem, Quantity: 1, PriceMinorUnits: &price},
	}}
	refunds := &stubSalesOrderRefundRepo{}
	boom := errors.New("no vat code")
	uc := appoms.NewCompletePickingUseCase(db, sessionRepo, salesOrderRepo, lineItemRepo, &stubSalesOrderLineItemStockMovementRepo{}, scanRepo, &stubAddLineItemForPickCompletion{priceErr: boom}, &stubRecordMovement{}, &stubReverseMovement{}, &stubStockAvailabilityChecker{}, &stubSKUFinderForShortfall{}, &stubOutboxRepo{}, &stubRefundRoutes{}, refunds)

	_, err := uc.Execute(context.Background(), appoms.CompletePickingInput{SessionID: "session-1", CompletedBy: "user-1"})

	require.ErrorIs(t, err, boom)
	assert.Empty(t, refunds.created)
}

type stubAddedPrices map[string]int64

func (s stubAddedPrices) AmountInclTax(_ context.Context, skuID string, quantity, _ int64) (int64, error) {
	return s[skuID] * quantity, nil
}

// #335: the review shows what finishing will record, the item added with
// a price priced as its order line (VAT on top here), and the message
// says the same.
func TestPreviewPackingCustomerMessage_showsTheRefundLessTheAddedItems(t *testing.T) {
	line := widget()
	line.TotalMinorUnits, line.TotalIncludesTax = 1000, true
	price := int64(300)
	added := omsDomain.PackScan{ID: "n-1", SKUID: "sku-sub", ActionType: omsDomain.PackScanActionNewItem, Quantity: 1, PriceMinorUnits: &price}
	f := newCompletePackingFixture([]omsDomain.SalesOrderLineItem{line}, []omsDomain.PackScan{refundScan("r-1", 2), added})
	p := &stubPreviewer{out: &appoms.CustomerMessageRender{State: "ready"}}
	uc := appoms.NewPreviewPackingCustomerMessageUseCase(newMockGormDBN(t, 1), f.sessions, f.orders, f.lineItems, f.scans,
		appoms.CustomerMessageDeps{Names: stubSKUNames{"sku-sub": "Widget XL"}, Prices: stubAddedPrices{"sku-sub": 363}}, p)

	got, err := uc.Execute(context.Background(), "session-1", "", "")

	require.NoError(t, err)
	assert.Equal(t, omsDomain.Settlement{RefundedMinor: 1000, AddedMinor: 363, ToPayBackMinor: 637,
		PerRefund: map[string]omsDomain.RefundShare{"r-1": {GoodsMinor: 1000, PayMinor: 637}}}, got.Money)
	data := p.got["data"].(map[string]any)
	assert.Equal(t, int64(637), data["refund_total_minor_units"])
	assert.Equal(t, int64(1000), data["refunded_total_minor_units"])
	assert.Equal(t, int64(363), data["added_total_minor_units"])
	assert.Equal(t, int64(0), data["still_to_pay_minor_units"])
	extras := data["extra_items"].([]map[string]any)
	assert.Equal(t, int64(363), extras[0]["amount_minor_units"])
	assert.Equal(t, int64(300), extras[0]["unit_price_minor_units"])
}
