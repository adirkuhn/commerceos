package stripe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripego "github.com/stripe/stripe-go/v82"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

const hookURL = "https://api.example.test/api/v1/webhooks/v1/tenant-1/stripe"

// fakeStripeHooks answers /v1/webhook_endpoints as Stripe's API reference
// documents it.
type fakeStripeHooks struct {
	t       *testing.T
	status  int
	deleted []string
	created map[string][]string
}

func (f *fakeStripeHooks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.status != 0 {
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"refused"}}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/webhook_endpoints":
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "url": "/v1/webhook_endpoints", "has_more": false, "data": []map[string]any{
			{"id": "we_old", "object": "webhook_endpoint", "url": hookURL},
			{"id": "we_other", "object": "webhook_endpoint", "url": "https://elsewhere.example/hook"},
		}})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/webhook_endpoints/"):
		id := strings.TrimPrefix(r.URL.Path, "/v1/webhook_endpoints/")
		f.deleted = append(f.deleted, id)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "object": "webhook_endpoint", "deleted": true})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/webhook_endpoints":
		require.NoError(f.t, r.ParseForm())
		f.created = r.PostForm
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "we_new", "object": "webhook_endpoint", "url": r.PostForm.Get("url"),
			"secret": "whsec_from_stripe"})
	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func stripeHooksAgainst(t *testing.T, f *fakeStripeHooks) *Webhooks {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return NewWebhooks(Config{APIKey: "sk_test_hooks", BaseURL: srv.URL, HTTPClient: srv.Client()})
}

func TestWebhooks_RegisterReplacesOursAndReturnsTheSecret(t *testing.T) {
	f := &fakeStripeHooks{t: t}

	secret, err := stripeHooksAgainst(t, f).Register(context.Background(), hookURL)

	require.NoError(t, err)
	assert.Equal(t, "whsec_from_stripe", secret)
	assert.Equal(t, []string{"we_old"}, f.deleted, "only our own endpoint is replaced")
	assert.Equal(t, []string{hookURL}, f.created["url"])
	assert.Equal(t, []string{"checkout.session.completed"}, f.created["enabled_events[0]"])
	assert.Equal(t, []string{stripego.APIVersion}, f.created["api_version"], "events come in the version the SDK reads")
}

func TestWebhooks_UnregisterRemovesOnlyOurs(t *testing.T) {
	f := &fakeStripeHooks{t: t}
	require.NoError(t, stripeHooksAgainst(t, f).Unregister(context.Background(), hookURL))
	assert.Equal(t, []string{"we_old"}, f.deleted)
}

func TestWebhooks_RefusalsAreTyped(t *testing.T) {
	cases := map[int]error{
		http.StatusUnauthorized: integrations.ErrPaymentWebhookKeyRejected,
		http.StatusForbidden:    integrations.ErrPaymentWebhookPermission,
		http.StatusBadRequest:   integrations.ErrPaymentWebhookFailed,
	}
	for status, want := range cases {
		_, err := stripeHooksAgainst(t, &fakeStripeHooks{t: t, status: status}).Register(context.Background(), hookURL)
		require.ErrorIs(t, err, want, "status %d", status)
	}
}
