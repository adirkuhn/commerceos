package revolut_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/revolut"
)

func TestClient_ListRefunds_readsListedRefundsAndWhatIsNotListed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/orders/ord_1", r.URL.Path)
		_, _ = w.Write([]byte(`{"id":"ord_1","order_amount":{"value":3270,"currency":"EUR"},"refunded_amount":{"value":1045,"currency":"EUR"},
			"related":[{"id":"ref_1","type":"refund","state":"COMPLETED","amount":{"value":545,"currency":"EUR"},"merchant_order_ext_ref":"r1"},
			           {"id":"ref_2","type":"refund","state":"FAILED","amount":200}]}`))
	}))
	defer srv.Close()
	c := revolut.NewClient(revolut.Config{APIKey: "k", BaseURL: srv.URL})

	got, err := c.ListRefunds(context.Background(), "ord_1")

	require.NoError(t, err)
	require.NotNil(t, got.PaidMinorUnits)
	assert.Equal(t, int64(3270), *got.PaidMinorUnits)
	assert.Equal(t, []integrations.PaymentRefund{
		{ID: "ref_1", OurReference: "r1", AmountMinorUnits: 545, CurrencyCode: "EUR", Status: integrations.PaymentRefundSucceeded},
		{ID: "ref_2", AmountMinorUnits: 200, CurrencyCode: "EUR", Status: integrations.PaymentRefundFailed},
		{ID: "unlisted:ord_1:500", AmountMinorUnits: 500, CurrencyCode: "EUR", Status: integrations.PaymentRefundSucceeded},
	}, got.Refunds, "refunded_amount beyond the listed refunds still counts")
}

func TestClient_CreateRefund_sendsOurReferenceAndKey(t *testing.T) {
	var body map[string]any
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/orders/ord_1/refund", r.URL.Path)
		key = r.Header.Get("Idempotency-Key")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		_, _ = w.Write([]byte(`{"id":"ref_9","type":"refund","state":"PENDING","order_amount":{"value":545,"currency":"EUR"}}`))
	}))
	defer srv.Close()
	c := revolut.NewClient(revolut.Config{APIKey: "k", BaseURL: srv.URL})

	got, err := c.CreateRefund(context.Background(), integrations.PaymentRefundRequest{ExternalPaymentID: "ord_1", AmountMinorUnits: 545,
		CurrencyCode: "EUR", Reason: "out of stock", OurReference: "r1", IdempotencyKey: "commerceos-refund-r1-0"})

	require.NoError(t, err)
	assert.Equal(t, integrations.PaymentRefund{ID: "ref_9", OurReference: "r1", AmountMinorUnits: 545, CurrencyCode: "EUR", Status: integrations.PaymentRefundPending}, got)
	assert.Equal(t, float64(545), body["amount"])
	assert.Equal(t, "r1", body["merchant_order_ext_ref"])
	assert.Equal(t, "commerceos-refund-r1-0", key)
}

func TestClient_CreateRefund_refusalsAreTypedAndServerErrorsUnclear(t *testing.T) {
	for code, refused := range map[int]bool{http.StatusBadRequest: true, http.StatusUnauthorized: true, http.StatusUnprocessableEntity: true,
		http.StatusTooManyRequests: false, http.StatusInternalServerError: false, http.StatusBadGateway: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"message":"no"}`))
		}))
		c := revolut.NewClient(revolut.Config{APIKey: "k", BaseURL: srv.URL})
		_, err := c.CreateRefund(context.Background(), integrations.PaymentRefundRequest{ExternalPaymentID: "ord_1", AmountMinorUnits: 545})
		srv.Close()
		require.Error(t, err)
		var r *integrations.PaymentRefundRefusedError
		assert.Equal(t, refused, errors.As(err, &r), code)
	}
}

func TestClient_CreateRefund_anUnreadableAnswerIsUnclear(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`not json`)) }))
	defer srv.Close()
	c := revolut.NewClient(revolut.Config{APIKey: "k", BaseURL: srv.URL})
	_, err := c.CreateRefund(context.Background(), integrations.PaymentRefundRequest{ExternalPaymentID: "ord_1", AmountMinorUnits: 545})
	require.Error(t, err)
	var r *integrations.PaymentRefundRefusedError
	assert.False(t, errors.As(err, &r))
}
