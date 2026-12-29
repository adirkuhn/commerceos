package invoices_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// Invoicing past paid orders in bulk (#326).

type pastOrdersStub struct {
	stubService
	gotFilter invoices.PastOrderFilter
	gotIDs    []string
	gotFiled  bool
	preview   appinvoices.PastOrdersPreview
	outcomes  []appinvoices.PastOrderOutcome
	failWith  error
}

func (s *pastOrdersStub) PreviewPastOrders(_ context.Context, f invoices.PastOrderFilter) (appinvoices.PastOrdersPreview, error) {
	s.gotFilter = f
	return s.preview, s.failWith
}

func (s *pastOrdersStub) InvoicePastOrders(_ context.Context, ids []string, filed bool) ([]appinvoices.PastOrderOutcome, error) {
	s.gotIDs, s.gotFiled = ids, filed
	return s.outcomes, s.failWith
}

func post(r *gin.Engine, path, tok, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

const previewPath, runPath = "/api/v1/invoices/from-orders/preview", "/api/v1/invoices/from-orders"

func TestPreviewInvoicePastOrders(t *testing.T) {
	at := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	s := &pastOrdersStub{preview: appinvoices.PastOrdersPreview{More: true, Orders: []appinvoices.PastOrderCheck{
		{PastOrder: invoices.PastOrder{SalesOrderID: "o-1", Number: "CO-1", Source: "woocommerce", PaymentMethod: "revolut_cc", Currency: "EUR", OccurredAt: at, TotalMinorUnits: 1210}},
		{PastOrder: invoices.PastOrder{SalesOrderID: "o-2"}, Err: invoices.ErrOrderInFiledPeriod},
		{PastOrder: invoices.PastOrder{SalesOrderID: "o-3"}, Err: errors.New("boom")},
	}}}

	w := post(guarded(s, nil), previewPath, bearer(t, middleware.RoleCustomerAdmin),
		`{"from":"2026-11-01","to":"2026-11-30","sources":["woocommerce"],"payment_methods":["revolut_cc"]}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), s.gotFilter.From)
	assert.Equal(t, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), s.gotFilter.To)
	assert.Equal(t, []string{"woocommerce"}, s.gotFilter.Sources)
	assert.Equal(t, []string{"revolut_cc"}, s.gotFilter.PaymentMethods)
	var body geninvoices.PastOrdersPreviewResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.True(t, body.Data.More)
	require.Len(t, body.Data.Orders, 3)
	assert.True(t, body.Data.Orders[0].Ready)
	assert.Equal(t, int64(1210), body.Data.Orders[0].TotalMinorUnits)
	assert.Nil(t, body.Data.Orders[0].ErrorCode)
	assert.False(t, body.Data.Orders[1].Ready)
	assert.Equal(t, "INVOICE_ORDER_IN_FILED_PERIOD", *body.Data.Orders[1].ErrorCode)
	assert.Equal(t, "INTERNAL", *body.Data.Orders[2].ErrorCode)
}

func TestPreviewInvoicePastOrders_errors(t *testing.T) {
	tok := bearer(t, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnauthorized, post(guarded(&pastOrdersStub{}, nil), previewPath, "", `{}`).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, post(guarded(&pastOrdersStub{}, nil), previewPath, tok, `{"from":"x"}`).Code)
	w := post(guarded(&pastOrdersStub{failWith: invoices.ErrPastOrdersRange}, nil), previewPath, tok, `{"from":"2026-11-30","to":"2026-11-01"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "INVOICE_PAST_ORDERS_INVALID_RANGE")
	assert.Equal(t, http.StatusInternalServerError, post(guarded(&stubService{}, nil), previewPath, tok, `{"from":"2026-11-01","to":"2026-11-30"}`).Code)
}

func TestInvoicePastOrders(t *testing.T) {
	s := &pastOrdersStub{outcomes: []appinvoices.PastOrderOutcome{
		{SalesOrderID: "o-1", InvoiceID: "inv-1"},
		{SalesOrderID: "o-2", Err: invoices.ErrOrderAlreadyInvoiced},
	}}

	w := post(guarded(s, nil), runPath, bearer(t, middleware.RoleCustomerAdmin), `{"sales_order_ids":["o-1","o-2"],"include_filed_periods":true}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"o-1", "o-2"}, s.gotIDs)
	assert.True(t, s.gotFiled)
	var body geninvoices.InvoicePastOrdersResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 2)
	assert.True(t, body.Data[0].Ok)
	assert.Equal(t, "inv-1", *body.Data[0].InvoiceId)
	assert.False(t, body.Data[1].Ok)
	assert.Nil(t, body.Data[1].InvoiceId)
	assert.Equal(t, "INVOICE_ORDER_ALREADY_INVOICED", *body.Data[1].ErrorCode)
}

func TestInvoicePastOrders_needsTheRule(t *testing.T) {
	s := &pastOrdersStub{}
	body := `{"sales_order_ids":["o-1"]}`
	assert.Equal(t, http.StatusUnauthorized, post(guarded(s, nil), runPath, "", body).Code)
	w := post(guarded(s, rulePerms{}), runPath, bearer(t, middleware.RoleCustomerUser), body)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Nil(t, s.gotIDs)
	w = post(guarded(s, rulePerms{"oms.invoices.from_orders": true}), runPath, bearer(t, middleware.RoleCustomerUser), body)
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestInvoicePastOrders_errors(t *testing.T) {
	tok := bearer(t, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, post(guarded(&pastOrdersStub{}, nil), runPath, tok, `{"sales_order_ids":"o-1"}`).Code)
	for _, err := range []error{invoices.ErrBulkEmpty, invoices.ErrBulkTooMany} {
		w := post(guarded(&pastOrdersStub{failWith: err}, nil), runPath, tok, `{"sales_order_ids":[]}`)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, err.Error())
	}
}
