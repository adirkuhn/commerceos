package incoming_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
)

// serveContract serves one request through the contract's request
// validation and checks a successful answer follows the contract too.
func serveContract(t *testing.T, svc *fakeSvc, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := genincoming.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genincoming.RegisterHandlers(g, incominghandler.NewHandler(svc).WithClock(func() time.Time { return day }))
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code < 300 {
		spec.Servers = nil
		router, err := gorillamux.NewRouter(spec)
		require.NoError(t, err)
		check := httptest.NewRequest(method, path[len("/api/v1"):], bytes.NewBufferString(body))
		check.Header.Set("Content-Type", "application/json")
		route, params, err := router.FindRoute(check)
		require.NoError(t, err)
		in := &openapi3filter.RequestValidationInput{Request: check, PathParams: params, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
		out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: w.Code, Header: w.Header(),
			Options: &openapi3filter.Options{IncludeResponseStatus: true}}
		out.SetBodyBytes(w.Body.Bytes())
		require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response follows the contract")
	}
	return w
}

func creditNoteFake() *fakeSvc {
	svc := newFake()
	d := svc.docs["d1"]
	d.Kind, d.Reference, d.CorrectsReference = incoming.CreditNote, "NC-1", "FAC FRA1/4685"
	d.Payments = []incoming.Payment{{ID: "p1", PaidOn: day, AmountMinor: -420}}
	svc.docs["d1"] = d
	return svc
}

const creditNoteInput = `{"kind": "credit_note", "supplier_id": "sup-1", "reference": "NC-1", "corrects_reference": "FAC FRA1/4685",
	"document_date": "2026-03-01", "due_date": null, "currency": "EUR", "prices_include_tax": false, "notes": "",
	"lines": [{"description": "Return", "quantity_milli": 1000, "unit_price_minor": 2000, "vat_code_id": "p21", "ledger_account_id": null}]}`

func TestUpdate_CreditNoteWithTheInvoiceItCorrects(t *testing.T) {
	svc := creditNoteFake()
	w := serveContract(t, svc, http.MethodPut, "/api/v1/incoming-documents/d1", creditNoteInput)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, incoming.CreditNote, svc.updated.Kind)
	assert.Equal(t, "FAC FRA1/4685", svc.updated.CorrectsReference)
	var resp genincoming.IncomingDocumentResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, genincoming.KindCreditNote, resp.Data.Kind)
	assert.Equal(t, "FAC FRA1/4685", resp.Data.CorrectsReference)
	assert.Equal(t, int64(2420), resp.Data.Totals.GrossMinor, "totals as printed")
	assert.Equal(t, int64(-2420+420), resp.Data.Settlement.BalanceMinor, "what the supplier still owes, as the books count it")
}

// A PUT sends every field: one without corrects_reference is refused.
func TestUpdate_CorrectsReferenceIsRequired(t *testing.T) {
	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(creditNoteInput), &body))
	delete(body, "corrects_reference")
	raw, err := json.Marshal(body)
	require.NoError(t, err)

	w := serveContract(t, creditNoteFake(), http.MethodPut, "/api/v1/incoming-documents/d1", string(raw))
	assert.GreaterOrEqual(t, w.Code, 400)
	assert.Contains(t, w.Body.String(), "corrects_reference")
}

func TestList_FiltersCreditNotes(t *testing.T) {
	w := serveContract(t, creditNoteFake(), http.MethodGet, "/api/v1/incoming-documents?kind=credit_note", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"kind":"credit_note"`)
}

