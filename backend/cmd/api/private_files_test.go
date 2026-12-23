package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

// privateFileRoutes serve the files kept in the private store. Each one
// needs a signed-in user: the files are never reachable by a public URL.
var privateFileRoutes = []string{
	"/api/v1/procurement/purchase-order-documents/0b7a3a8e-3b0e-4f7e-9d43-1c1f8f6f0a11/file",
	"/api/v1/procurement/receiving-records/0b7a3a8e-3b0e-4f7e-9d43-1c1f8f6f0a11/invoice-file",
	"/api/v1/inventory/discards/0b7a3a8e-3b0e-4f7e-9d43-1c1f8f6f0a11/photo",
	"/api/v1/deliveries/payouts/0b7a3a8e-3b0e-4f7e-9d43-1c1f8f6f0a11/files/5d2e1c0b-7a4f-4b8e-9c3d-2f1e0a9b8c7d",
}

func TestPrivateFileRoutes_needASignedInUser(t *testing.T) {
	r := testRouter(t)
	registered := map[string]bool{}
	for _, rt := range r.Routes() {
		registered[rt.Method+" "+rt.Path] = true
	}
	for _, want := range []string{
		"GET /api/v1/procurement/purchase-order-documents/:id/file",
		"GET /api/v1/procurement/receiving-records/:id/invoice-file",
		"GET /api/v1/inventory/discards/:id/photo",
		"GET /api/v1/deliveries/payouts/:id/files/:fileId",
	} {
		assert.True(t, registered[want], want)
	}
	for _, path := range privateFileRoutes {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusUnauthorized, w.Code, path)
	}
}
