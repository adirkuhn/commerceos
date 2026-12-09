package bookkeeping_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genbookkeeping "github.com/adirkuhn/commerceos/api/bookkeeping"
	"github.com/adirkuhn/commerceos/domain/vat"
	bookkeepinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/bookkeeping"
)

func init() { gin.SetMode(gin.TestMode) }

type stubListVATCodes struct {
	out []vat.Code
	err error
}

func (s stubListVATCodes) Execute(context.Context) ([]vat.Code, error) { return s.out, s.err }

type stubImport struct {
	out     []vat.Code
	err     error
	country string
}

func (s *stubImport) Execute(_ context.Context, country string) ([]vat.Code, error) {
	s.country = country
	return s.out, s.err
}

func handler(list stubListVATCodes) *bookkeepinghandler.Handler {
	return bookkeepinghandler.NewHandler(list, &stubImport{})
}

func serve(h *bookkeepinghandler.Handler, method, path string, body ...string) *httptest.ResponseRecorder {
	r := gin.New()
	genbookkeeping.RegisterHandlers(r.Group("/api/v1"), h)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	if len(body) > 0 {
		req = httptest.NewRequest(method, path, strings.NewReader(body[0]))
		req.Header.Set("Content-Type", "application/json")
	}
	r.ServeHTTP(w, req)
	return w
}

func TestImportVatCodes(t *testing.T) {
	imp := &stubImport{out: []vat.Code{{ID: "v1", Key: "sales_high", Name: "21% btw", Kind: vat.Sales, RateBasisPoints: 2100, Active: true, IsDefault: true}}}
	h := bookkeepinghandler.NewHandler(stubListVATCodes{}, imp)

	w := serve(h, http.MethodPost, "/api/v1/vat-codes/import", `{"country":"NL"}`)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "NL", imp.country)
	assert.Contains(t, w.Body.String(), `"is_default":true`)
}

func TestImportVatCodes_unsupportedCountry(t *testing.T) {
	h := bookkeepinghandler.NewHandler(stubListVATCodes{}, &stubImport{err: fmt.Errorf("importVATCodes: %w", vat.ErrUnsupportedCountry)})

	w := serve(h, http.MethodPost, "/api/v1/vat-codes/import", `{"country":"BR"}`)

	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "VAT_CODE_UNSUPPORTED_COUNTRY")
}

func TestListTaxCountries(t *testing.T) {
	w := serve(handler(stubListVATCodes{}), http.MethodGet, "/api/v1/tax-countries")

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[{"country":"NL","vat_codes":true,"chart_schemes":["nl-rgs-3.8"]}]}`, w.Body.String())
}

func TestListVatCodes(t *testing.T) {
	h := handler(stubListVATCodes{out: []vat.Code{
		{ID: "v1", Key: "sales_high", Name: "21% VAT", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Active: true},
		{ID: "v2", Key: "sales_exempt", Name: "Exempt from VAT", Kind: vat.Sales, Active: true, Position: 1},
	}})

	w := serve(h, http.MethodGet, "/api/v1/vat-codes")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data, 2)
	assert.Equal(t, map[string]any{
		"id": "v1", "key": "sales_high", "name": "21% VAT", "kind": "sales", "rate_basis_points": float64(2100),
		"boxes": []any{"1a"}, "active": true, "position": float64(0), "is_default": false,
	}, body.Data[0])
	assert.Equal(t, []any{}, body.Data[1]["boxes"], "never null")
}

func TestListVatCodes_internalErrorIsNotLeaked(t *testing.T) {
	h := handler(stubListVATCodes{err: errors.New("secret dsn")})

	w := serve(h, http.MethodGet, "/api/v1/vat-codes")

	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}
