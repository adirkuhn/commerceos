package revolut

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

const hookURL = "https://api.example.test/api/v1/webhooks/v1/tenant-1/revolut"

// fakeMerchant answers the Merchant API's webhook operations as its
// published OpenAPI document (2026-10-06) describes them.
type fakeMerchant struct {
	t       *testing.T
	status  int // forced status for every call, 0 = normal
	hooks   []map[string]any
	deleted []string
	created map[string]any
}

func (f *fakeMerchant) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	assert.Equal(f.t, "Bearer sk_revolut", r.Header.Get("Authorization"))
	assert.Equal(f.t, merchantAPIVersion, r.Header.Get("Revolut-Api-Version"))
	if f.status != 0 {
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"code":"unauthorized","timestamp":1}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/webhooks":
		_ = json.NewEncoder(w).Encode(map[string]any{"webhooks": f.hooks})
	case r.Method == http.MethodDelete && len(r.URL.Path) > len("/api/webhooks/"):
		f.deleted = append(f.deleted, r.URL.Path[len("/api/webhooks/"):])
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && r.URL.Path == "/api/webhooks":
		require.NoError(f.t, json.NewDecoder(r.Body).Decode(&f.created))
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "wh-new", "url": f.created["url"], "events": f.created["events"],
			"signing_secret": "wsk_from_revolut"})
	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func webhooksAgainst(t *testing.T, f *fakeMerchant) *Webhooks {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return NewWebhooks(Config{APIKey: "sk_revolut", BaseURL: srv.URL + "/api"})
}

func TestWebhooks_RegisterReplacesOursAndReturnsTheSecret(t *testing.T) {
	f := &fakeMerchant{t: t, hooks: []map[string]any{
		{"id": "wh-old", "url": hookURL, "events": []string{"ORDER_COMPLETED"}},
		{"id": "wh-other", "url": "https://elsewhere.example/hook", "events": []string{"ORDER_COMPLETED"}},
	}}

	secret, err := webhooksAgainst(t, f).Register(context.Background(), hookURL)

	require.NoError(t, err)
	assert.Equal(t, "wsk_from_revolut", secret)
	assert.Equal(t, []string{"wh-old"}, f.deleted, "only our own endpoint is replaced")
	assert.Equal(t, hookURL, f.created["url"])
	assert.Equal(t, []any{"ORDER_COMPLETED"}, f.created["events"])
}

func TestWebhooks_UnregisterRemovesOnlyOurs(t *testing.T) {
	f := &fakeMerchant{t: t, hooks: []map[string]any{
		{"id": "wh-old", "url": hookURL, "events": []string{"ORDER_COMPLETED"}},
		{"id": "wh-other", "url": "https://elsewhere.example/hook", "events": []string{"ORDER_COMPLETED"}},
	}}

	require.NoError(t, webhooksAgainst(t, f).Unregister(context.Background(), hookURL))
	assert.Equal(t, []string{"wh-old"}, f.deleted)
}

func TestWebhooks_RefusalsAreTyped(t *testing.T) {
	cases := map[int]error{
		http.StatusUnauthorized: integrations.ErrPaymentWebhookKeyRejected,
		http.StatusForbidden:    integrations.ErrPaymentWebhookPermission,
		http.StatusBadGateway:   integrations.ErrPaymentWebhookFailed,
	}
	for status, want := range cases {
		_, err := webhooksAgainst(t, &fakeMerchant{t: t, status: status}).Register(context.Background(), hookURL)
		require.ErrorIs(t, err, want, "status %d", status)
		assert.NotContains(t, err.Error(), "sk_revolut", "the key never shows in an error")
	}
}
