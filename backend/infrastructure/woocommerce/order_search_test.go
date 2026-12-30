package woocommerce

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchOrders_asksWooToSearchOnePage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/wp-json/wc/v3/orders", r.URL.Path)
		assert.Equal(t, "CB-0077", r.URL.Query().Get("search"))
		assert.Equal(t, "10", r.URL.Query().Get("per_page"))
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 912, "number": "CB-0077", "status": "processing"}})
	}))
	t.Cleanup(server.Close)
	client, err := NewFactoryWithPolicy(loopbackAllowed).NewClient(server.URL, "ck", "cs")
	require.NoError(t, err)

	got, err := client.SearchOrders(context.Background(), "CB-0077")

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, 912, got[0].ID)
	assert.Equal(t, "CB-0077", got[0].Number)
}
