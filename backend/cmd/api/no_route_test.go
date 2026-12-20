package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// serve sends one request through the full API router, signed in as a
// super admin so no auth or role gate answers first.
func serve(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", "Bearer "+superAdminAcrossTenants(t))
	w := httptest.NewRecorder()
	testRouter(t).ServeHTTP(w, req)
	return w
}

func requireEnvelope(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	require.Equal(t, status, w.Code, w.Body.String())
	assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
	var resp struct {
		Data  json.RawMessage      `json:"data"`
		Error *middleware.APIError `json:"error"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), "body is not JSON: %q", w.Body.String())
	assert.Equal(t, "null", string(resp.Data))
	require.NotNil(t, resp.Error)
	assert.Equal(t, code, resp.Error.Code)
	assert.NotEmpty(t, resp.Error.Message)
}

// #250: a path the API does not serve answers 404 in the standard
// envelope, not Gin's plain-text "404 page not found".
func TestUnknownRouteAnswersEnvelope404(t *testing.T) {
	for _, path := range []string{
		"/api/v1/no-such-route",
		"/api/v1/collections/00000000-0000-0000-0000-000000000009/no-such-child",
		"/storefront/v1/no-such-route",
		"/no-such-route",
	} {
		t.Run(path, func(t *testing.T) {
			requireEnvelope(t, serve(t, http.MethodGet, path), http.StatusNotFound, "NOT_FOUND")
		})
	}
}

// #250 regression: the route #248 removed is an unknown route like any
// other.
func TestRemovedCollectionProductsRouteAnswersEnvelope404(t *testing.T) {
	w := serve(t, http.MethodPut, "/api/v1/collections/00000000-0000-0000-0000-000000000009/products")
	requireEnvelope(t, w, http.StatusNotFound, "NOT_FOUND")
}

// #250: a wrong method on a path the API serves answers 405 in the
// envelope, naming the methods it does take.
func TestWrongMethodAnswersEnvelope405(t *testing.T) {
	w := serve(t, http.MethodDelete, "/api/v1/collections")
	requireEnvelope(t, w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED")
	assert.Contains(t, w.Header().Get("Allow"), http.MethodGet)
}

// #250: with HandleMethodNotAllowed on, a CORS preflight (OPTIONS, a
// method no route registers) still gets CORS's own 204, not a 405.
func TestPreflightStillAnswers204(t *testing.T) {
	for _, path := range []string{"/api/v1/collections", "/api/v1/no-such-route"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, path, nil)
			req.Header.Set("Origin", "http://admin.example.test")
			req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			w := httptest.NewRecorder()
			testRouter(t).ServeHTTP(w, req)
			assert.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
			assert.NotEmpty(t, w.Header().Get("Access-Control-Allow-Methods"))
			assert.Empty(t, w.Body.String())
		})
	}
}
