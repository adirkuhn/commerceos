package bookkeeping_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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

func serve(h *bookkeepinghandler.Handler, method, path string) *httptest.ResponseRecorder {
	r := gin.New()
	genbookkeeping.RegisterHandlers(r.Group("/api/v1"), h)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestListVatCodes(t *testing.T) {
	h := bookkeepinghandler.NewHandler(stubListVATCodes{out: []vat.Code{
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
		"boxes": []any{"1a"}, "active": true, "position": float64(0),
	}, body.Data[0])
	assert.Equal(t, []any{}, body.Data[1]["boxes"], "never null")
}

func TestListVatCodes_internalErrorIsNotLeaked(t *testing.T) {
	h := bookkeepinghandler.NewHandler(stubListVATCodes{err: errors.New("secret dsn")})

	w := serve(h, http.MethodGet, "/api/v1/vat-codes")

	require.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "secret")
}
