package stripe_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/integrations"
	commercestripe "github.com/adirkuhn/commerceos/infrastructure/stripe"
)

// fakeStripe answers the few refund endpoints, made-up data only.
type fakeStripe struct {
	mu          sync.Mutex
	created     []url.Values
	idempotency []string
	createCode  int
	createBody  string
}

func (f *fakeStripe) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/checkout/sessions/cs_1":
			_, _ = w.Write([]byte(`{"id":"cs_1","object":"checkout.session","payment_intent":"pi_1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payment_intents/pi_1":
			_, _ = w.Write([]byte(`{"id":"pi_1","object":"payment_intent","amount":3270,"amount_received":3270,"currency":"eur"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/refunds":
			assert.Equal(t, "pi_1", r.URL.Query().Get("payment_intent"))
			_, _ = w.Write([]byte(`{"object":"list","has_more":false,"url":"/v1/refunds","data":[
				{"id":"re_1","object":"refund","amount":545,"currency":"eur","status":"succeeded","metadata":{"commerceos_refund_id":"r1"}},
				{"id":"re_2","object":"refund","amount":100,"currency":"eur","status":"pending","metadata":{}},
				{"id":"re_3","object":"refund","amount":200,"currency":"eur","status":"canceled","metadata":{}}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
			require.NoError(t, r.ParseForm())
			f.mu.Lock()
			f.created = append(f.created, r.Form)
			f.idempotency = append(f.idempotency, r.Header.Get("Idempotency-Key"))
			f.mu.Unlock()
			if f.createCode != 0 {
				w.WriteHeader(f.createCode)
				_, _ = w.Write([]byte(f.createBody))
				return
			}
			_, _ = w.Write([]byte(`{"id":"re_9","object":"refund","amount":` + r.Form.Get("amount") + `,"currency":"eur","status":"succeeded","metadata":{"commerceos_refund_id":"` + r.Form.Get("metadata[commerceos_refund_id]") + `"}}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func newFakeStripe(t *testing.T, f *fakeStripe) *commercestripe.Client {
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	return commercestripe.NewClient(commercestripe.Config{APIKey: "sk_test_x", BaseURL: srv.URL})
}

func TestClient_ListRefunds_readsThePaymentsRefundsAndWhatWasReceived(t *testing.T) {
	c := newFakeStripe(t, &fakeStripe{})
	for _, id := range []string{"cs_1", "pi_1"} {
		got, err := c.ListRefunds(context.Background(), id)
		require.NoError(t, err)
		require.NotNil(t, got.PaidMinorUnits)
		assert.Equal(t, int64(3270), *got.PaidMinorUnits)
		assert.Equal(t, "EUR", got.CurrencyCode)
		assert.Equal(t, []integrations.PaymentRefund{
			{ID: "re_1", OurReference: "r1", AmountMinorUnits: 545, CurrencyCode: "EUR", Status: integrations.PaymentRefundSucceeded},
			{ID: "re_2", AmountMinorUnits: 100, CurrencyCode: "EUR", Status: integrations.PaymentRefundPending},
			{ID: "re_3", AmountMinorUnits: 200, CurrencyCode: "EUR", Status: integrations.PaymentRefundFailed},
		}, got.Refunds)
	}
}

func TestClient_CreateRefund_sendsOurReferenceAndTheIdempotencyKey(t *testing.T) {
	f := &fakeStripe{}
	c := newFakeStripe(t, f)
	for _, amount := range []int64{1, 10, 205, 100000} {
		got, err := c.CreateRefund(context.Background(), integrations.PaymentRefundRequest{
			ExternalPaymentID: "cs_1", AmountMinorUnits: amount, CurrencyCode: "EUR", Reason: "out of stock",
			OurReference: "r1", IdempotencyKey: "commerceos-refund-r1-0",
		})
		require.NoError(t, err)
		assert.Equal(t, "re_9", got.ID)
		assert.Equal(t, "r1", got.OurReference)
		assert.Equal(t, amount, got.AmountMinorUnits, "cents reach Stripe exactly")
	}
	require.Len(t, f.created, 4)
	assert.Equal(t, "pi_1", f.created[0].Get("payment_intent"))
	assert.Equal(t, "1", f.created[0].Get("amount"))
	assert.Equal(t, "100000", f.created[3].Get("amount"))
	assert.Equal(t, "r1", f.created[0].Get("metadata[commerceos_refund_id]"))
	assert.Equal(t, "out of stock", f.created[0].Get("metadata[reason]"))
	assert.Equal(t, "commerceos-refund-r1-0", f.idempotency[0])
}

func TestClient_CreateRefund_aClearRefusalIsTyped(t *testing.T) {
	c := newFakeStripe(t, &fakeStripe{createCode: http.StatusBadRequest,
		createBody: `{"error":{"type":"invalid_request_error","code":"amount_too_large","message":"Refund amount is greater than unrefunded amount"}}`})
	_, err := c.CreateRefund(context.Background(), integrations.PaymentRefundRequest{ExternalPaymentID: "pi_1", AmountMinorUnits: 9999, OurReference: "r1"})
	var refused *integrations.PaymentRefundRefusedError
	require.True(t, errors.As(err, &refused), err)
	assert.Contains(t, refused.Reason, "amount_too_large")
}

func TestClient_CreateRefund_aRateLimitOrIdempotencyConflictIsUnclear(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
	}{
		{http.StatusTooManyRequests, `{"error":{"type":"invalid_request_error","code":"rate_limit","message":"slow down"}}`},
		{http.StatusBadRequest, `{"error":{"type":"idempotency_error","message":"keys reused with other parameters"}}`},
	} {
		c := newFakeStripe(t, &fakeStripe{createCode: tc.code, createBody: tc.body})
		_, err := c.CreateRefund(context.Background(), integrations.PaymentRefundRequest{ExternalPaymentID: "pi_1", AmountMinorUnits: 545, OurReference: "r1"})
		require.Error(t, err)
		var refused *integrations.PaymentRefundRefusedError
		assert.False(t, errors.As(err, &refused), "it may have paid: %v", err)
	}
}
