package woocommerce

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// refundStore is a fake WooCommerce store's refunds endpoint: it keeps
// every request body and answers with status/body.
type refundStore struct {
	t        *testing.T
	calls    atomic.Int32
	method   string
	path     string
	body     map[string]any
	status   int
	answer   string
	ctype    string
	delay    time.Duration
	listPage map[string]string
}

func (s *refundStore) serve() integrationsDomain.WooClient {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)
		s.method, s.path = r.Method, r.URL.Path
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", wpJSON)
			_, _ = io.WriteString(w, s.listPage[r.URL.Query().Get("page")])
			return
		}
		raw, _ := io.ReadAll(r.Body)
		s.body = nil
		require.NoError(s.t, json.Unmarshal(raw, &s.body))
		if s.delay > 0 {
			time.Sleep(s.delay)
		}
		ctype := s.ctype
		if ctype == "" {
			ctype = wpJSON
		}
		w.Header().Set("Content-Type", ctype)
		w.WriteHeader(s.status)
		_, _ = io.WriteString(w, s.answer)
	}))
	s.t.Cleanup(server.Close)
	client, err := NewFactoryWithPolicy(loopbackAllowed).NewClient(server.URL, "ck", "cs")
	require.NoError(s.t, err)
	return client
}

const paidRefund = `{"id": 901, "amount": "5.45", "reason": "out of stock", "refunded_payment": true,
	"meta_data": [{"id": 1, "key": "commerceos_refund_id", "value": "r1"}]}`

func TestCreateOrderRefund_asksTheGatewayToPayAndNeverRestocks(t *testing.T) {
	s := &refundStore{t: t, status: http.StatusCreated, answer: paidRefund}
	client := s.serve()

	got, err := client.CreateOrderRefund(context.Background(), "1234", integrationsDomain.WooRefundInput{
		Amount: "5.45", Reason: "out of stock", OurRefundID: "r1", PayThroughGateway: true,
	})

	require.NoError(t, err)
	assert.Equal(t, int32(1), s.calls.Load())
	assert.Equal(t, http.MethodPost, s.method)
	assert.Equal(t, "/wp-json/wc/v3/orders/1234/refunds", s.path)
	assert.Equal(t, "5.45", s.body["amount"])
	assert.Equal(t, "out of stock", s.body["reason"])
	assert.Equal(t, true, s.body["api_refund"], "the gateway pays the money back")
	assert.Equal(t, false, s.body["api_restock"], "CommerceOS owns the stock: WooCommerce must not add it back")
	assert.Equal(t, []any{map[string]any{"key": "commerceos_refund_id", "value": "r1"}}, s.body["meta_data"])
	assert.NotContains(t, s.body, "line_items", "by amount only")
	assert.Equal(t, integrationsDomain.WooRefund{ID: "901", Amount: "5.45", Reason: "out of stock", OurRefundID: "r1", RefundedPayment: true}, got)
}

// Recorded only: WooCommerce's manual refund, the gateway is not asked.
func TestCreateOrderRefund_recordOnlyAsksNoGateway(t *testing.T) {
	s := &refundStore{t: t, status: http.StatusCreated, answer: paidRefund}
	client := s.serve()

	_, err := client.CreateOrderRefund(context.Background(), "1234", integrationsDomain.WooRefundInput{
		Amount: "5.45", Reason: "out of stock", OurRefundID: "r1",
	})

	require.NoError(t, err)
	assert.Equal(t, false, s.body["api_refund"], "recorded in WooCommerce only, no money moved")
	assert.Equal(t, false, s.body["api_restock"])
}

func TestCreateOrderRefund_namesTheLineWhenKnown(t *testing.T) {
	s := &refundStore{t: t, status: http.StatusCreated, answer: paidRefund}
	client := s.serve()

	_, err := client.CreateOrderRefund(context.Background(), "1234", integrationsDomain.WooRefundInput{
		Amount: "5.45", Reason: "out of stock", OurRefundID: "r1",
		LineItems: []integrationsDomain.WooRefundLine{
			{LineID: 11, Quantity: 1, RefundTotal: "4.50", RefundTax: []integrationsDomain.WooRefundTax{{TaxRateID: 3, Amount: "0.95"}}},
			{LineID: 12, Quantity: 2, RefundTotal: "1.00"},
		},
	})

	require.NoError(t, err)
	assert.Equal(t, []any{
		map[string]any{"id": float64(11), "quantity": float64(1), "refund_total": 4.5,
			"refund_tax": []any{map[string]any{"id": float64(3), "refund_total": 0.95}}},
		map[string]any{"id": float64(12), "quantity": float64(2), "refund_total": float64(1)},
	}, s.body["line_items"])
}

// What WooCommerce answers decides whether the refund failed for sure (a
// clear refusal: no money moved, no automatic retry) or is unclear (the
// gateway may have paid: read the store before anything else is sent).
// Either way the request is sent once: the adapter never retries.
func TestCreateOrderRefund_tellsAClearRefusalFromAnUnclearAnswer(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		ctype   string
		answer  string
		refused string
	}{
		{"amount too high", http.StatusBadRequest, "", `{"code":"woocommerce_rest_invalid_order_refund","message":"Invalid refund amount.","data":{"status":400}}`, "Invalid refund amount."},
		{"order gone", http.StatusNotFound, "", `{"code":"woocommerce_rest_shop_order_invalid_id","message":"Invalid ID.","data":{"status":404}}`, "Invalid ID."},
		{"gateway refused (WooCommerce rolled the refund back)", http.StatusInternalServerError, "", `{"code":"woocommerce_rest_cannot_create_order_refund","message":"Refund failed: the charge was disputed","data":{"status":500}}`, "Refund failed: the charge was disputed"},
		{"key rejected", http.StatusUnauthorized, "", `{"code":"woocommerce_rest_cannot_create","message":"Sorry, you are not allowed to create resources.","data":{"status":401}}`, "rejected the API key"},
		{"key may not write", http.StatusForbidden, "", `{"code":"woocommerce_rest_cannot_create","message":"Sorry, you are not allowed to create resources.","data":{"status":403}}`, "lacks permission"},
		{"server error", http.StatusInternalServerError, "", `{"code":"internal_server_error","message":"There has been a critical error on this website."}`, ""},
		{"bad gateway", http.StatusBadGateway, "text/html", `<html>502</html>`, ""},
		{"too many requests", http.StatusTooManyRequests, "", `{"code":"rest_too_many","message":"slow down"}`, ""},
		{"firewall page", http.StatusForbidden, "text/html", `<html>Access denied</html>`, ""},
		{"html error page", http.StatusBadRequest, "text/html", `<html>Bad request</html>`, ""},
		{"created, unreadable answer", http.StatusCreated, "", `<html>`, ""},
		{"created, empty answer", http.StatusCreated, "", ``, ""},
		{"created without an id", http.StatusCreated, "", `{"amount":"5.45"}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &refundStore{t: t, status: tc.status, ctype: tc.ctype, answer: tc.answer}
			client := s.serve()

			_, err := client.CreateOrderRefund(context.Background(), "1234", integrationsDomain.WooRefundInput{Amount: "5.45", OurRefundID: "r1"})

			require.Error(t, err)
			assert.Equal(t, int32(1), s.calls.Load(), "sent once, never retried")
			var refused *integrationsDomain.PaymentRefundRefusedError
			if tc.refused == "" {
				assert.False(t, errors.As(err, &refused), "unclear, not refused: %v", err)
				return
			}
			require.True(t, errors.As(err, &refused), "a clear refusal: %v", err)
			assert.Contains(t, refused.Reason, tc.refused)
		})
	}
}

func TestCreateOrderRefund_aTimeoutIsUnclear(t *testing.T) {
	s := &refundStore{t: t, status: http.StatusCreated, answer: paidRefund, delay: 300 * time.Millisecond}
	client := s.serve()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := client.CreateOrderRefund(ctx, "1234", integrationsDomain.WooRefundInput{Amount: "5.45", OurRefundID: "r1"})

	require.Error(t, err)
	var refused *integrationsDomain.PaymentRefundRefusedError
	assert.False(t, errors.As(err, &refused))
	assert.Equal(t, int32(1), s.calls.Load())
}

func TestListOrderRefunds_readsOurIDAndWhetherTheGatewayPaid(t *testing.T) {
	s := &refundStore{t: t, listPage: map[string]string{"1": `[
		{"id": 901, "amount": "5.45", "reason": "out of stock", "refunded_payment": true,
		 "meta_data": [{"id": 1, "key": "_other", "value": {"a": 1}}, {"id": 2, "key": "commerceos_refund_id", "value": "r1"}]},
		{"id": 902, "amount": "3.00", "reason": "", "refunded_payment": false, "meta_data": []}
	]`, "2": `[]`}}
	client := s.serve()

	got, err := client.ListOrderRefunds(context.Background(), "1234")

	require.NoError(t, err)
	assert.Equal(t, "/wp-json/wc/v3/orders/1234/refunds", s.path)
	assert.Equal(t, []integrationsDomain.WooRefund{
		{ID: "901", Amount: "5.45", Reason: "out of stock", OurRefundID: "r1", RefundedPayment: true},
		{ID: "902", Amount: "3.00", RefundedPayment: false},
	}, got, "902 was made in WooCommerce's admin as a manual refund")
}

func TestListOrderRefunds_aRejectedKeyIsTyped(t *testing.T) {
	url := storeAnswering(t, http.StatusUnauthorized, wpJSON, `{"code":"woocommerce_rest_cannot_view","message":"Sorry, you cannot list resources."}`)
	client, err := NewFactoryWithPolicy(loopbackAllowed).NewClient(url, "ck", "cs")
	require.NoError(t, err)

	_, err = client.ListOrderRefunds(context.Background(), "1234")

	assert.ErrorIs(t, err, integrationsDomain.ErrWooAuthRejected)
}
