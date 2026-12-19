package oms_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

const draftID = "6a0d1c2b-3e4f-4a5b-9c6d-7e8f9a0b1c2d"

// stubDrafts serves every draft endpoint; tests reset it with reset().
type stubDrafts struct {
	gotID      string
	gotContent string
	out        *omsDomain.OrderDraft
	list       []omsDomain.OrderDraft
	err        error
	deleted    bool
}

var testDrafts = &stubDrafts{}

func (s *stubDrafts) reset() { *s = stubDrafts{} }

func (s *stubDrafts) Create(_ context.Context, content json.RawMessage) (*omsDomain.OrderDraft, error) {
	s.gotContent = string(content)
	return s.out, s.err
}
func (s *stubDrafts) Update(_ context.Context, id string, content json.RawMessage) (*omsDomain.OrderDraft, error) {
	s.gotID, s.gotContent = id, string(content)
	return s.out, s.err
}
func (s *stubDrafts) Get(_ context.Context, id string) (*omsDomain.OrderDraft, error) {
	s.gotID = id
	return s.out, s.err
}
func (s *stubDrafts) List(context.Context) ([]omsDomain.OrderDraft, error) { return s.list, s.err }
func (s *stubDrafts) Delete(_ context.Context, id string) error {
	s.gotID, s.deleted = id, true
	return s.err
}

var draftStamp = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

func sampleDraft() *omsDomain.OrderDraft {
	return &omsDomain.OrderDraft{ID: draftID, Content: json.RawMessage(`{"billing":{"company":"Example Shop B.V."},"currency_code":"EUR","total_minor_units":1210,"line_items":[{}]}`),
		CreatedAt: draftStamp, UpdatedAt: draftStamp}
}

func draftsRouterDo(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := newTestRouter(&stubListSalesOrders{}, &stubGetSalesOrder{}, &stubCreateSalesOrder{}, &stubUpdateSalesOrder{},
		&stubDeleteSalesOrder{}, &stubLinkLineItemSKU{}, &stubRetryStockDecrement{}, &stubForceAcceptStock{})
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

const sampleDraftJSON = `{"id":"` + draftID + `","customer_name":"Example Shop B.V.","currency_code":"EUR","total_minor_units":1210,"line_count":1,
	"created_at":"2026-11-27T09:00:00Z","updated_at":"2026-11-27T09:00:00Z"`

func TestCreateSalesOrderDraft(t *testing.T) {
	testDrafts.reset()
	t.Cleanup(testDrafts.reset)
	testDrafts.out = sampleDraft()

	w := draftsRouterDo(t, http.MethodPost, "/api/v1/sales-order-drafts", `{"content":{"customer_note":"call first"}}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.JSONEq(t, `{"customer_note":"call first"}`, testDrafts.gotContent)
	assert.JSONEq(t, `{"data":`+sampleDraftJSON+`,"content":`+string(sampleDraft().Content)+`}}`, w.Body.String())
}

func TestUpdateSalesOrderDraft(t *testing.T) {
	testDrafts.reset()
	t.Cleanup(testDrafts.reset)
	testDrafts.out = sampleDraft()

	w := draftsRouterDo(t, http.MethodPut, "/api/v1/sales-order-drafts/"+draftID, `{"content":{"customer_note":"x"}}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, draftID, testDrafts.gotID)
	assert.JSONEq(t, `{"customer_note":"x"}`, testDrafts.gotContent)
}

func TestSalesOrderDraft_errors(t *testing.T) {
	cases := map[string]struct {
		err  error
		want int
	}{
		"gone":      {omsDomain.ErrDraftNotFound, http.StatusNotFound},
		"too large": {omsDomain.ErrDraftTooLarge, http.StatusUnprocessableEntity},
		// #231: a colleague's draft, for one who may change only their own.
		"not yours": {omsDomain.ErrOrderDraftNotYours, http.StatusForbidden},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			testDrafts.reset()
			t.Cleanup(testDrafts.reset)
			testDrafts.err = tc.err

			w := draftsRouterDo(t, http.MethodPut, "/api/v1/sales-order-drafts/"+draftID, `{"content":{}}`)
			assert.Equal(t, tc.want, w.Code)

			w = draftsRouterDo(t, http.MethodDelete, "/api/v1/sales-order-drafts/"+draftID, "")
			assert.Equal(t, tc.want, w.Code)
		})
	}
}

func TestGetSalesOrderDraft(t *testing.T) {
	testDrafts.reset()
	t.Cleanup(testDrafts.reset)
	testDrafts.out = sampleDraft()

	w := draftsRouterDo(t, http.MethodGet, "/api/v1/sales-order-drafts/"+draftID, "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, draftID, testDrafts.gotID)
}

func TestListSalesOrderDrafts_summariesOnly(t *testing.T) {
	testDrafts.reset()
	t.Cleanup(testDrafts.reset)
	testDrafts.list = []omsDomain.OrderDraft{*sampleDraft()}

	w := draftsRouterDo(t, http.MethodGet, "/api/v1/sales-order-drafts", "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":[`+sampleDraftJSON+`}]}`, w.Body.String())
}

func TestListSalesOrderDrafts_noneIsAnEmptyList(t *testing.T) {
	testDrafts.reset()
	t.Cleanup(testDrafts.reset)

	w := draftsRouterDo(t, http.MethodGet, "/api/v1/sales-order-drafts", "")

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[]}`, w.Body.String())
}

func TestDeleteSalesOrderDraft(t *testing.T) {
	testDrafts.reset()
	t.Cleanup(testDrafts.reset)

	w := draftsRouterDo(t, http.MethodDelete, "/api/v1/sales-order-drafts/"+draftID, "")

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.True(t, testDrafts.deleted)
	assert.Equal(t, draftID, testDrafts.gotID)
}

func TestCreateSalesOrder_confirmsADraft(t *testing.T) {
	create := &stubCreateSalesOrder{out: &appoms.CreateSalesOrderResult{SalesOrder: omsDomain.SalesOrder{ID: "so-1"}}}
	r := newTestRouter(&stubListSalesOrders{}, &stubGetSalesOrder{}, create, &stubUpdateSalesOrder{},
		&stubDeleteSalesOrder{}, &stubLinkLineItemSKU{}, &stubRetryStockDecrement{}, &stubForceAcceptStock{})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sales-orders", strings.NewReader(`{"draft_id":"`+draftID+`","warehouse_id":"w-1","currency_code":"EUR",
		"occurred_at":"2026-11-27T09:00:00Z","line_items":[{"free_line":true,"name":"Installation","quantity":1,"price_minor_units":100}]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.NotNil(t, create.gotInput.DraftID)
	assert.Equal(t, draftID, *create.gotInput.DraftID)
}

// #231 follow-up: a caller who may confirm only their own drafts gets 403
// SALES_ORDER_DRAFT_NOT_YOURS for a colleague's draft; their own goes
// through.
func TestCreateSalesOrder_confirmingAColleaguesDraftIsRefused(t *testing.T) {
	const theirs = "7b1e2d3c-4f50-4a6b-8c7d-8e9fa0b1c2d3"
	send := func(id string) *httptest.ResponseRecorder {
		create := &stubCreateSalesOrder{out: &appoms.CreateSalesOrderResult{SalesOrder: omsDomain.SalesOrder{ID: "so-1"}}}
		if id == theirs {
			create.err = fmt.Errorf("createSalesOrder: %w", omsDomain.ErrOrderDraftNotYours)
		}
		r := newTestRouter(&stubListSalesOrders{}, &stubGetSalesOrder{}, create, &stubUpdateSalesOrder{},
			&stubDeleteSalesOrder{}, &stubLinkLineItemSKU{}, &stubRetryStockDecrement{}, &stubForceAcceptStock{})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sales-orders", strings.NewReader(`{"draft_id":"`+id+`","warehouse_id":"w-1","currency_code":"EUR",
			"occurred_at":"2026-11-27T09:00:00Z","line_items":[{"free_line":true,"name":"Installation","quantity":1,"price_minor_units":100}]}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	w := send(theirs)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "SALES_ORDER_DRAFT_NOT_YOURS", body.Error.Code)

	assert.Equal(t, http.StatusCreated, send(draftID).Code)
}
