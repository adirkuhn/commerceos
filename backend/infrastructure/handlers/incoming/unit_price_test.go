package incoming_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genincoming "github.com/adirkuhn/commerceos/api/incoming"
	"github.com/adirkuhn/commerceos/domain/incoming"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// validated mounts the handler behind its OpenAPI contract, as cmd/api.
func validated(t *testing.T, svc *fakeSvc) *gin.Engine {
	t.Helper()
	spec, err := genincoming.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.OpenAPIValidator(spec))
	genincoming.RegisterHandlers(g, incominghandler.NewHandler(svc).WithClock(func() time.Time { return day }))
	return r
}

func receiptWith(line map[string]any) map[string]any {
	return map[string]any{
		"kind": "receipt", "supplier_id": nil, "reference": nil, "corrects_reference": nil, "document_date": "2026-03-01", "due_date": nil,
		"currency": "EUR", "prices_include_tax": true, "notes": nil, "lines": []map[string]any{line},
	}
}

func TestUpdate_TakesTheExactUnitPrice(t *testing.T) {
	svc := newFake()
	w := do(validated(t, svc), http.MethodPut, "/api/v1/incoming-documents/d1", receiptWith(map[string]any{
		"description": "Diesel", "quantity_milli": 40250, "unit_price_minor": 188, "unit_price": "1.879", "vat_code_id": "p21"}))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, svc.updated.Lines, 1)
	require.NotNil(t, svc.updated.Lines[0].UnitPriceE4)
	assert.Equal(t, int64(18790), *svc.updated.Lines[0].UnitPriceE4)
}

// A client from before unit_price sends only the price in cents.
func TestUpdate_PriceInCentsOnlyStillWorks(t *testing.T) {
	svc := newFake()
	w := do(validated(t, svc), http.MethodPut, "/api/v1/incoming-documents/d1", receiptWith(map[string]any{
		"description": "Coffee", "quantity_milli": 1000, "unit_price_minor": 350, "vat_code_id": "p9"}))

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, int64(350), svc.updated.Lines[0].UnitPriceMinor)
	assert.Nil(t, svc.updated.Lines[0].UnitPriceE4)
}

func TestUpdate_RefusesAUnitPriceWithMoreThan4Decimals(t *testing.T) {
	svc := newFake()
	w := do(validated(t, svc), http.MethodPut, "/api/v1/incoming-documents/d1", receiptWith(map[string]any{
		"description": "Diesel", "quantity_milli": 40250, "unit_price_minor": 188, "unit_price": "1.87999"}))

	require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "INCOMING_UNIT_PRICE_TOO_PRECISE")
	assert.Empty(t, svc.updated.Lines, "nothing saved")
}

// The API takes a dot only; the admin turns a typed comma into one.
func TestUpdate_UnitPriceWithACommaIsRefused(t *testing.T) {
	svc := newFake()
	w := do(validated(t, svc), http.MethodPut, "/api/v1/incoming-documents/d1", receiptWith(map[string]any{
		"description": "Diesel", "quantity_milli": 40250, "unit_price_minor": 188, "unit_price": "1,879"}))
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "VALIDATION_ERROR")

	w = do(router(svc), http.MethodPut, "/api/v1/incoming-documents/d1", receiptWith(map[string]any{
		"description": "Diesel", "quantity_milli": 40250, "unit_price_minor": 188, "unit_price": "1,879"}))
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "the handler refuses it too")
	assert.Contains(t, w.Body.String(), "INCOMING_UNIT_PRICE_INVALID")
	assert.Empty(t, svc.updated.Lines)
}

func TestGet_ShowsTheExactUnitPrice(t *testing.T) {
	svc := newFake()
	d := svc.docs["d1"]
	l := incoming.Line{ID: "l1", Description: "Diesel", QuantityMilli: 40250, VATCodeID: ptr("p21"), VATRateBasisPoints: 2100}
	l.SetUnitPriceE4(18790)
	d.Lines, d.PricesIncludeTax = []incoming.Line{l}, true
	svc.docs["d1"] = d
	svc.choice = &incoming.LineChoice{Lines: []incoming.Line{l}, PricesIncludeTax: true}

	w := do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genincoming.IncomingDocumentResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	got := resp.Data
	assert.Equal(t, "1.879", got.Lines[0].UnitPrice)
	assert.Equal(t, int64(188), got.Lines[0].UnitPriceMinor)
	assert.Equal(t, int64(7563), got.Lines[0].AmountMinor)
	assert.Equal(t, int64(7563), got.Totals.GrossMinor)
	assert.Equal(t, int64(1313), got.Totals.VatMinor)
	assert.Equal(t, int64(6250), got.Totals.NetMinor)
	require.NotNil(t, got.Reading)
	require.NotNil(t, got.Reading.LineChoice)
	assert.Equal(t, "1.879", got.Reading.LineChoice.Lines[0].UnitPrice)

	svc.docs["d1"] = svc.docs["d1"]
	d.Lines[0] = incoming.Line{ID: "l1", Description: "Paper", QuantityMilli: 1000, UnitPriceMinor: 1000}
	svc.docs["d1"] = d
	w = do(router(svc), http.MethodGet, "/api/v1/incoming-documents/d1", nil)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "10.00", resp.Data.Lines[0].UnitPrice, "whole cents keep 2 decimals")
}
