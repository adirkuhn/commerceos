package bol_test

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/bol"
)

func tokenOr(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/token" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 299})
		return true
	}
	return false
}

func TestClient_GetOffer_readsEANStockAndPrices(t *testing.T) {
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if tokenOr(w, r) {
			return
		}
		assert.Equal(t, "/offers/offer-1", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"offerId": "offer-1", "ean": "2000000000015", "reference": "W-1", "onHoldByRetailer": false,
			"pricing": map[string]any{"bundlePrices": []map[string]any{{"quantity": 1, "unitPrice": 12.49}}},
			"stock":   map[string]any{"amount": 7, "managedByRetailer": true},
		})
	})
	got, err := bol.NewAdapter(client).GetOffer(t.Context(), "offer-1")
	require.NoError(t, err)
	assert.Equal(t, "2000000000015", got.EAN)
	assert.Equal(t, 7, got.StockAmount)
	require.Len(t, got.Prices, 1)
	assert.Equal(t, 12.49, got.Prices[0].UnitPrice)
}

func TestClient_ListOffers_byEANOrReference(t *testing.T) {
	var queries []string
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if tokenOr(w, r) {
			return
		}
		queries = append(queries, r.URL.RawQuery)
		_ = json.NewEncoder(w).Encode(map[string]any{"offers": []map[string]any{{"offerId": "offer-1", "ean": "2000000000015"}}})
	})
	got, err := client.ListOffers(t.Context(), "2000000000015", "")
	require.NoError(t, err)
	require.Len(t, got, 1)
	_, err = client.ListOffers(t.Context(), "", "W 1")
	require.NoError(t, err)
	assert.Equal(t, []string{"eans=2000000000015", "reference=W+1"}, queries)
}

func TestClient_SetOfferStockAndDelete(t *testing.T) {
	var calls []string
	var body string
	_, client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if tokenOr(w, r) {
			return
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPatch {
			b, _ := io.ReadAll(r.Body)
			body = string(b)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	require.NoError(t, client.SetOfferStock(t.Context(), "offer-1", 0))
	require.NoError(t, client.DeleteOffer(t.Context(), "offer-1"))
	assert.Equal(t, []string{"PATCH /offers/offer-1", "DELETE /offers/offer-1"}, calls)
	assert.JSONEq(t, `{"stock":{"amount":0,"managedByRetailer":true}}`, body, "only the stock is sent")
}
