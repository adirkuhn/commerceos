package orderpayments_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genorderpayments "github.com/adirkuhn/commerceos/api/orderpayments"
	appchannels "github.com/adirkuhn/commerceos/application/channels"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	orderpaymentshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/orderpayments"
)

func init() { gin.SetMode(gin.TestMode) }

type stubBackfill struct {
	out *appchannels.BackfillWooOrderPaymentsResult
	err error
	got appchannels.BackfillWooOrderPaymentsInput
}

func (s *stubBackfill) Execute(_ context.Context, in appchannels.BackfillWooOrderPaymentsInput) (*appchannels.BackfillWooOrderPaymentsResult, error) {
	s.got = in
	return s.out, s.err
}

type stubChargeLines struct {
	out *appchannels.BackfillOrderChargeLinesResult
	got appchannels.BackfillOrderChargeLinesInput
}

func (s *stubChargeLines) Execute(_ context.Context, in appchannels.BackfillOrderChargeLinesInput) (*appchannels.BackfillOrderChargeLinesResult, error) {
	s.got = in
	return s.out, nil
}

type stubMissingLines struct {
	out *appchannels.BackfillOrderMissingLinesResult
	got appchannels.BackfillOrderMissingLinesInput
}

func (s *stubMissingLines) Execute(_ context.Context, in appchannels.BackfillOrderMissingLinesInput) (*appchannels.BackfillOrderMissingLinesResult, error) {
	s.got = in
	return s.out, nil
}

func newTestRouter(t *testing.T, h *orderpaymentshandler.Handler) *gin.Engine {
	t.Helper()
	spec, err := genorderpayments.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genorderpayments.RegisterHandlers(g, h)
	return r
}

func post(r *gin.Engine, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/connections/conn-1/backfill-order-payments", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestBackfillWooOrderPayments_firstBatch(t *testing.T) {
	uc := &stubBackfill{out: &appchannels.BackfillWooOrderPaymentsResult{Checked: 25, Updated: 20, Errors: []string{"woo order 9: fetch: boom"}, NextCursor: "123_so-9"}}

	w := post(newTestRouter(t, orderpaymentshandler.NewHandler(uc, &stubChargeLines{}, &stubMissingLines{}, &stubPOSDiscounts{}, &stubOffTotal{})), `{}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appchannels.BackfillWooOrderPaymentsInput{ConnectionID: "conn-1"}, uc.got)
	assert.JSONEq(t, `{"data":{"checked":25,"updated":20,"errors":["woo order 9: fetch: boom"],"next_cursor":"123_so-9"},"error":null}`, w.Body.String())
}

func TestBackfillWooOrderPayments_lastBatchHasNullCursorAndEmptyErrors(t *testing.T) {
	uc := &stubBackfill{out: &appchannels.BackfillWooOrderPaymentsResult{Checked: 3}}

	w := post(newTestRouter(t, orderpaymentshandler.NewHandler(uc, &stubChargeLines{}, &stubMissingLines{}, &stubPOSDiscounts{}, &stubOffTotal{})), `{"cursor":"123_so-9"}`)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "123_so-9", uc.got.Cursor)
	assert.JSONEq(t, `{"data":{"checked":3,"updated":0,"errors":[],"next_cursor":null},"error":null}`, w.Body.String())
}

func TestBackfillWooOrderPayments_mapsErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code int
	}{
		"connection not found": {integrationsDomain.ErrConnectionNotFound, http.StatusNotFound},
		"not a woo connection": {integrationsDomain.ErrProviderNotSupported, http.StatusUnprocessableEntity},
		"bad cursor":           {appchannels.ErrInvalidBackfillCursor, http.StatusUnprocessableEntity},
		"woo unreachable":      {integrationsDomain.ErrWooRequestFailed, http.StatusBadGateway},
		"anything else":        {errors.New("db down"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			w := post(newTestRouter(t, orderpaymentshandler.NewHandler(&stubBackfill{err: tc.err}, &stubChargeLines{}, &stubMissingLines{}, &stubPOSDiscounts{}, &stubOffTotal{})), `{}`)
			assert.Equal(t, tc.code, w.Code)
		})
	}
}

func TestBackfillWooOrderPayments_contractRejectsAMalformedBody(t *testing.T) {
	uc := &stubBackfill{out: &appchannels.BackfillWooOrderPaymentsResult{}}
	w := post(newTestRouter(t, orderpaymentshandler.NewHandler(uc, &stubChargeLines{}, &stubMissingLines{}, &stubPOSDiscounts{}, &stubOffTotal{})), `{"cursor":42}`)
	assert.GreaterOrEqual(t, w.Code, 400)
	assert.Less(t, w.Code, 500)
	assert.Empty(t, uc.got.ConnectionID)
}

func TestBackfillOrderChargeLines_reportsTheBatch(t *testing.T) {
	uc := &stubChargeLines{out: &appchannels.BackfillOrderChargeLinesResult{Processed: 25, LinesCreated: 31, OffTotal: []string{"CO-7"}, NextCursor: "so-25"}}
	r := newTestRouter(t, orderpaymentshandler.NewHandler(&stubBackfill{}, uc, &stubMissingLines{}, &stubPOSDiscounts{}, &stubOffTotal{}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sales-order-backfills/charge-lines", bytes.NewBufferString(`{"cursor":"so-0"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "so-0", uc.got.Cursor)
	assert.JSONEq(t, `{"data":{"processed":25,"lines_created":31,"off_total":["CO-7"],"errors":[],"next_cursor":"so-25"},"error":null}`, w.Body.String())
}

func TestBackfillOrderMissingLines_reportsTheBatch(t *testing.T) {
	uc := &stubMissingLines{out: &appchannels.BackfillOrderMissingLinesResult{Processed: 25, LinesCreated: 40, UnlinkedLines: 3,
		StillOff: []appchannels.StillOffTotal{{Number: "CO-7", Reason: appchannels.OffTotalTotalDiffers, OffByMinorUnits: -120}}, NextCursor: "so-25"}}
	r := newTestRouter(t, orderpaymentshandler.NewHandler(&stubBackfill{}, &stubChargeLines{}, uc, &stubPOSDiscounts{}, &stubOffTotal{}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sales-order-backfills/missing-lines", bytes.NewBufferString(`{"cursor":"so-0"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "so-0", uc.got.Cursor)
	assert.JSONEq(t, `{"data":{"processed":25,"lines_created":40,"unlinked_lines":3,"still_off":[{"number":"CO-7","reason":"total_differs","off_by_minor_units":-120}],"errors":[],"next_cursor":"so-25"},"error":null}`, w.Body.String())
}

type stubPOSDiscounts struct {
	out *appoms.SpreadPOSDiscountsResult
	err error
	got appoms.SpreadPOSDiscountsInput
}

func (s *stubPOSDiscounts) Execute(_ context.Context, in appoms.SpreadPOSDiscountsInput) (*appoms.SpreadPOSDiscountsResult, error) {
	s.got = in
	return s.out, s.err
}

type stubOffTotal struct {
	out *appoms.ListOrdersOffTotalResult
	err error
	got appoms.ListOrdersOffTotalInput
}

func (s *stubOffTotal) Execute(_ context.Context, in appoms.ListOrdersOffTotalInput) (*appoms.ListOrdersOffTotalResult, error) {
	s.got = in
	return s.out, s.err
}

func serve(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestSpreadPOSDiscounts_isADryRunUnlessApplied(t *testing.T) {
	uc := &stubPOSDiscounts{out: &appoms.SpreadPOSDiscountsResult{Processed: 2,
		Orders: []appoms.POSDiscountOrder{{OrderID: "o1", Number: "P-1", CurrencyCode: "EUR", Status: appoms.POSDiscountRepairable,
			TotalMinorUnits: 900, DiscountTotalMinorUnits: 100, LinesBefore: 1000, LinesAfter: 900,
			Lines: []appoms.DiscountSpreadLine{{LineID: "l1", Name: "Tea", TotalBefore: 1000, TotalAfter: 900, TotalTaxBefore: 83, TotalTaxAfter: 74, TotalIncludesTax: true}}}},
		Skipped:    []appoms.POSDiscountOrder{{OrderID: "o2", Number: "P-2", CurrencyCode: "EUR", Status: appoms.POSDiscountPosted}},
		NextCursor: "o2"}}
	r := newTestRouter(t, orderpaymentshandler.NewHandler(&stubBackfill{}, &stubChargeLines{}, &stubMissingLines{}, uc, &stubOffTotal{}))

	w := serve(r, http.MethodPost, "/api/v1/sales-order-backfills/pos-discounts", `{}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.False(t, uc.got.Apply, "nothing is written unless asked")
	assert.JSONEq(t, `{"data":{"applied":false,"processed":2,"orders":[{"order_id":"o1","number":"P-1","currency_code":"EUR","status":"repairable",
		"total_minor_units":900,"discount_total_minor_units":100,"lines_before_minor_units":1000,"lines_after_minor_units":900,
		"lines":[{"line_id":"l1","name":"Tea","total_before_minor_units":1000,"total_after_minor_units":900,"total_tax_before_minor_units":83,"total_tax_after_minor_units":74,"total_includes_tax":true}]}],
		"skipped":[{"order_id":"o2","number":"P-2","currency_code":"EUR","status":"posted","total_minor_units":0,"discount_total_minor_units":0,"lines_before_minor_units":0,"lines_after_minor_units":0,"lines":[]}],
		"errors":[],"next_cursor":"o2"},"error":null}`, w.Body.String())

	w = serve(r, http.MethodPost, "/api/v1/sales-order-backfills/pos-discounts", `{"cursor":"o0","apply":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appoms.SpreadPOSDiscountsInput{Cursor: "o0", Apply: true}, uc.got)
}

func TestSpreadPOSDiscounts_aBadCursorIs422(t *testing.T) {
	r := newTestRouter(t, orderpaymentshandler.NewHandler(&stubBackfill{}, &stubChargeLines{}, &stubMissingLines{},
		&stubPOSDiscounts{err: appoms.ErrInvalidOrderCursor}, &stubOffTotal{}))
	w := serve(r, http.MethodPost, "/api/v1/sales-order-backfills/pos-discounts", `{"cursor":"x"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestListOrdersOffTotal_pages(t *testing.T) {
	at := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	uc := &stubOffTotal{out: &appoms.ListOrdersOffTotalResult{Orders: []omsDomain.OrderOffTotal{{ID: "o1", Number: "P-1", Origin: "pos", CurrencyCode: "EUR",
		OccurredAt: at, TotalMinorUnits: 900, LinesTotalMinorUnits: 1000, TaxTotalMinorUnits: 74, LinesTaxMinorUnits: 83, DiscountTotalMinorUnits: 100}},
		NextCursor: "o1"}}
	r := newTestRouter(t, orderpaymentshandler.NewHandler(&stubBackfill{}, &stubChargeLines{}, &stubMissingLines{}, &stubPOSDiscounts{}, uc))

	w := serve(r, http.MethodGet, "/api/v1/sales-order-backfills/off-total?check=vat&cursor=o0&limit=1", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appoms.ListOrdersOffTotalInput{Check: omsDomain.OffTotalCheckVAT, Cursor: "o0", Limit: 1}, uc.got)
	assert.JSONEq(t, `{"data":{"orders":[{"id":"o1","number":"P-1","origin":"pos","currency_code":"EUR","occurred_at":"2026-10-01T12:00:00Z",
		"total_minor_units":900,"lines_total_minor_units":1000,"tax_total_minor_units":74,"lines_tax_minor_units":83,"discount_total_minor_units":100}],
		"next_cursor":"o1"},"error":null}`, w.Body.String())
}

func TestListOrdersOffTotal_contractRejectsAnUnknownCheck(t *testing.T) {
	uc := &stubOffTotal{}
	r := newTestRouter(t, orderpaymentshandler.NewHandler(&stubBackfill{}, &stubChargeLines{}, &stubMissingLines{}, &stubPOSDiscounts{}, uc))
	w := serve(r, http.MethodGet, "/api/v1/sales-order-backfills/off-total?check=both", "")
	assert.GreaterOrEqual(t, w.Code, 400)
	assert.Less(t, w.Code, 500)
}
