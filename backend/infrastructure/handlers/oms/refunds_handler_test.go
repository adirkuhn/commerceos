package oms_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubRefunds struct {
	list    omsDomain.SalesOrderRefunds
	listErr error
	open    map[string]int64
	openErr error
	paidErr error
	gotIn   appoms.MarkRefundPaidInput
	calls   int
}

func (s *stubRefunds) List(_ context.Context, _ string) (omsDomain.SalesOrderRefunds, error) {
	return s.list, s.listErr
}

func (s *stubRefunds) Get(_ context.Context, id string) (*omsDomain.SalesOrderRefund, error) {
	for _, r := range s.list {
		if r.ID == id {
			return &r, nil
		}
	}
	return nil, omsDomain.ErrSalesOrderRefundNotFound
}

func (s *stubRefunds) OpenMinorUnits(_ context.Context, _ []string) (map[string]int64, error) {
	return s.open, s.openErr
}

func (s *stubRefunds) MarkPaid(_ context.Context, in appoms.MarkRefundPaidInput) (*omsDomain.SalesOrderRefund, error) {
	s.gotIn, s.calls = in, s.calls+1
	if s.paidErr != nil {
		return nil, s.paidErr
	}
	paidOn := in.Payment.PaidOn
	return &omsDomain.SalesOrderRefund{ID: in.RefundID, SalesOrderID: in.SalesOrderID, ItemName: "Product B", Quantity: 1,
		AmountMinorUnits: 545, CurrencyCode: "EUR", State: omsDomain.RefundStatePaid, PaidOn: &paidOn, Reference: in.Payment.Reference}, nil
}

func refundsRouter(uc *stubRefunds) *gin.Engine {
	return routerFor(middleware.RoleCustomerUser, refundsHandler(&stubListSalesOrders{}, &stubGetSalesOrder{}, uc))
}

// refundsHandler is the handler with its list, detail and refunds use
// cases given.
func refundsHandler(list *stubListSalesOrders, get *stubGetSalesOrder, uc omshandler.RefundsUC) *omshandler.Handler {
	s := newLockStubs()
	return omshandler.NewHandler(list, get, &stubCreateSalesOrder{}, &stubUpdateSalesOrder{},
		&stubDeleteSalesOrder{}, &stubLinkLineItemSKU{}, &stubRetryStockDecrement{}, &stubForceAcceptStock{},
		&stubAddSalesOrderLineItem{}, s.startPicking, &stubGetPickingSession{}, &stubTouchPickingSession{}, &stubResetPickingSession{},
		&stubScanPickItem{}, &stubSubstituteLineItem{}, &stubRefundLineItem{},
		&stubResolvePickScanCode{}, &stubDeletePickScan{}, &stubPausePicking{}, &stubCompletePicking{}, &stubBulkUpdateSalesOrderStatus{},
		&stubListSalesOrderActivities{},
		s.startPacking, &stubGetPackingSession{}, &stubTouchPackingSession{}, &stubResetPackingSession{},
		&stubScanPackItem{}, &stubDeletePackScan{}, &stubCompletePacking{}, &stubBuildPickList{}, s.queue, s.markPicked, &stubResolvePickScanCode{},
		omshandler.SessionLockUseCases{ReleasePacking: s.releasePacking, ReleasePicking: s.releasePicking, TakeOverPacking: s.takeOverPacking, TakeOverPicking: s.takeOverPicking}, s.pickingQueue, &stubListSalesOrderLineChanges{}).
		WithOrigins(&stubOriginLister{}).WithCharges(&stubChargeLister{}).WithRefunds(uc)
}

func TestMarkSalesOrderRefundPaid_returnsThePaidRefund(t *testing.T) {
	uc := &stubRefunds{}

	w := doRequest(refundsRouter(uc), "POST", "/api/v1/sales-orders/so-1/refunds/r-1/mark-paid",
		map[string]any{"paid_on": "2026-12-23", "reference": "re_9"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "so-1", uc.gotIn.SalesOrderID)
	assert.Equal(t, "r-1", uc.gotIn.RefundID)
	assert.Equal(t, "2026-12-23", uc.gotIn.Payment.PaidOn.Format(time.DateOnly))
	assert.Equal(t, "re_9", uc.gotIn.Payment.Reference)
	assert.Equal(t, "00000000-0000-4000-8000-000000000001", uc.gotIn.UserID)
	var resp genoms.SalesOrderRefundResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	assert.Equal(t, genoms.SalesOrderRefundStatePaid, resp.Data.State)
	assert.Equal(t, "2026-12-23", resp.Data.PaidOn.Format(time.DateOnly))
}

func TestMarkSalesOrderRefundPaid_withoutADateIsUnprocessable(t *testing.T) {
	for name, body := range map[string]any{"no date": map[string]any{"reference": "x"}, "not json": "nope", "bad date": map[string]any{"paid_on": "23-12-2026"}} {
		uc := &stubRefunds{}
		w := doRequest(refundsRouter(uc), "POST", "/api/v1/sales-orders/so-1/refunds/r-1/mark-paid", body)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, name)
		assert.Zero(t, uc.calls, name)
	}
}

func TestMarkSalesOrderRefundPaid_mapsErrors(t *testing.T) {
	cases := map[error]int{
		omsDomain.ErrSalesOrderNotFound:       http.StatusNotFound,
		omsDomain.ErrSalesOrderRefundNotFound: http.StatusNotFound,
		omsDomain.ErrRefundPaidOnInFuture:     http.StatusUnprocessableEntity,
		omsDomain.ErrRefundReferenceTooLong:   http.StatusUnprocessableEntity,
	}
	for err, code := range cases {
		w := doRequest(refundsRouter(&stubRefunds{paidErr: err}), "POST", "/api/v1/sales-orders/so-1/refunds/r-1/mark-paid",
			map[string]any{"paid_on": "2026-12-23"})
		assert.Equal(t, code, w.Code, err)
		assert.Contains(t, w.Body.String(), err.Error())
	}
}

func TestListSalesOrderRefunds(t *testing.T) {
	li := "li-1"
	uc := &stubRefunds{list: omsDomain.SalesOrderRefunds{{ID: "r-1", SalesOrderID: "so-1", LineItemID: &li, ItemName: "Product B",
		Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR", State: omsDomain.RefundStateOpen}}}

	w := doRequest(refundsRouter(uc), "GET", "/api/v1/sales-orders/so-1/refunds", nil)

	require.Equal(t, http.StatusOK, w.Code)
	var resp genoms.SalesOrderRefundListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data.Refunds, 1)
	assert.Equal(t, "r-1", resp.Data.Refunds[0].Id)
	assert.Equal(t, genoms.SalesOrderRefundStateOpen, resp.Data.Refunds[0].State)
	assert.Nil(t, resp.Data.Refunds[0].PaidOn)

	w = doRequest(refundsRouter(&stubRefunds{listErr: omsDomain.ErrSalesOrderNotFound}), "GET", "/api/v1/sales-orders/so-1/refunds", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestListSalesOrders_carriesOpenRefundsAndTheRefundFilter(t *testing.T) {
	list := &stubListSalesOrders{out: &appoms.ListSalesOrdersResult{
		SalesOrders: []omsDomain.SalesOrder{{ID: "so-1", NeedsManualRefundReview: true}, {ID: "so-2"}}, Total: 2,
	}}
	h := refundsHandler(list, &stubGetSalesOrder{}, &stubRefunds{open: map[string]int64{"so-1": 545}})

	w := doRequest(routerFor(middleware.RoleCustomerUser, h), "GET", "/api/v1/sales-orders?refund=open", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, list.gotInput.RefundOpen)
	var resp genoms.SalesOrderListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data.SalesOrders, 2)
	assert.Equal(t, int64(545), *resp.Data.SalesOrders[0].OpenRefundMinorUnits)
	assert.True(t, *resp.Data.SalesOrders[0].NeedsManualRefundReview)
	assert.Equal(t, int64(0), *resp.Data.SalesOrders[1].OpenRefundMinorUnits)

	w = doRequest(routerFor(middleware.RoleCustomerUser, h), "GET", "/api/v1/sales-orders?refund=closed", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "only open is a refund filter")
}

func TestGetSalesOrder_includesItsRefunds(t *testing.T) {
	get := &stubGetSalesOrder{out: &appoms.GetSalesOrderResult{SalesOrder: omsDomain.SalesOrder{ID: "so-1"}}}
	uc := &stubRefunds{list: omsDomain.SalesOrderRefunds{{ID: "r-1", SalesOrderID: "so-1", ItemName: "Product B", Quantity: 1,
		AmountMinorUnits: 545, CurrencyCode: "EUR", State: omsDomain.RefundStateOpen}}, open: map[string]int64{"so-1": 545}}

	w := doRequest(routerFor(middleware.RoleCustomerUser, refundsHandler(&stubListSalesOrders{}, get, uc)), "GET", "/api/v1/sales-orders/so-1", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genoms.SalesOrderDetailResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data.Refunds)
	require.Len(t, *resp.Data.Refunds, 1)
	assert.Equal(t, "r-1", (*resp.Data.Refunds)[0].Id)
	assert.Equal(t, int64(545), *resp.Data.SalesOrder.OpenRefundMinorUnits)
}

func TestGetSalesOrderRefund(t *testing.T) {
	uc := &stubRefunds{list: omsDomain.SalesOrderRefunds{{ID: "r-1", SalesOrderID: "so-1", ItemName: "Product B", Quantity: 1,
		AmountMinorUnits: 545, CurrencyCode: "EUR", State: omsDomain.RefundStateOpen}}}

	w := doRequest(refundsRouter(uc), "GET", "/api/v1/sales-order-refunds/r-1", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"sales_order_id":"so-1"`)

	w = doRequest(refundsRouter(uc), "GET", "/api/v1/sales-order-refunds/missing", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// A refund recorded after the invoice was issued says whether a credit
// note credits it, or one is due (#295).
func TestListSalesOrderRefunds_saysWhenACreditNoteIsDue(t *testing.T) {
	inv, note := "inv-1", "cn-1"
	uc := &stubRefunds{list: omsDomain.SalesOrderRefunds{
		{ID: "r-1", SalesOrderID: "so-1", ItemName: "Product B", Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR",
			State: omsDomain.RefundStateOpen, InvoiceID: &inv, CreditNoteID: &note, AfterInvoiceIssued: true},
		{ID: "r-2", SalesOrderID: "so-1", ItemName: "Product A", Quantity: 1, AmountMinorUnits: 1090, CurrencyCode: "EUR",
			State: omsDomain.RefundStateOpen, InvoiceID: &inv, AfterInvoiceIssued: true},
		{ID: "r-3", SalesOrderID: "so-1", ItemName: "Product C", Quantity: 1, AmountMinorUnits: 100, CurrencyCode: "EUR",
			State: omsDomain.RefundStateOpen, InvoiceID: &inv},
	}}

	w := doRequest(refundsRouter(uc), "GET", "/api/v1/sales-orders/so-1/refunds", nil)

	require.Equal(t, http.StatusOK, w.Code)
	var resp genoms.SalesOrderRefundListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	got := resp.Data.Refunds
	require.Len(t, got, 3)
	assert.Equal(t, "cn-1", *got[0].CreditNoteId)
	assert.True(t, got[0].AfterInvoiceIssued)
	assert.False(t, got[0].CreditNoteDue)
	assert.True(t, got[1].CreditNoteDue)
	assert.False(t, got[2].AfterInvoiceIssued, "in the invoice, made net of it")
	assert.False(t, got[2].CreditNoteDue)
}
