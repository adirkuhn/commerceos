//go:build integration

package repositories_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/refundroutes"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/woocommerce"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/netguard"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// fakeWooShop is a made-up WooCommerce shop speaking the REST API: one
// order (1234, €32.70 paid online) and the refunds made of it. It keeps
// every refund request it got and the money its gateway paid back.
type fakeWooShop struct {
	mu       sync.Mutex
	requests []map[string]any
	refunds  []map[string]any
}

func (s *fakeWooShop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/orders/1234":
		_, _ = io.WriteString(w, `{"id": 1234, "status": "processing", "currency": "EUR", "total": "32.70",
			"payment_method": "mollie_wc_gateway_ideal", "date_paid_gmt": "2026-12-25T09:00:00",
			"line_items": [
				{"id": 11, "name": "Product A", "quantity": 1, "total": "22.52", "total_tax": "4.73", "taxes": [{"id": 3, "total": "4.73"}]},
				{"id": 12, "name": "Product B", "quantity": 1, "total": "4.50", "total_tax": "0.95", "taxes": [{"id": 3, "total": "0.95"}]}
			]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/orders/1234/refunds":
		_ = json.NewEncoder(w).Encode(s.refunds)
	case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/orders/1234/refunds":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.requests = append(s.requests, body)
		refund := map[string]any{"id": 901 + len(s.refunds), "amount": body["amount"], "reason": body["reason"],
			"refunded_payment": body["api_refund"] == true, "meta_data": body["meta_data"]}
		s.refunds = append(s.refunds, refund)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(refund)
	default:
		http.NotFound(w, r)
	}
}

func (s *fakeWooShop) sent() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.requests...)
}

// A refund of a WooCommerce order paid online, end to end over the real
// database and the real Woo adapter wired as the API and the scheduler
// wire it: paid once through the shop, the line named, stock never put
// back in WooCommerce; a second run sends nothing.
func TestWooRefundRoute_Integration_paysOnceThroughTheShop(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	shop := &fakeWooShop{}
	server := httptest.NewServer(shop)
	t.Cleanup(server.Close)
	const secret = "0123456789abcdef0123456789abcdef"
	encrypted, err := crypto.Encrypt(secret, "cs")
	require.NoError(t, err)

	orderID, lineID := seedRefundOrder(t, db, ctx)
	var connID string
	paid := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		conn := &integrationsDomain.Connection{TenantID: tenant.IDFromContext(ctx), Provider: integrationsDomain.ProviderWooCommerce,
			StoreURL: integrationsDomain.StoreURL(server.URL), ConsumerKey: "ck", ConsumerSecretEncrypted: encrypted,
			Status: integrationsDomain.StatusConnected, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewConnectionRepo(db).Create(ctx, conn); err != nil {
			return err
		}
		connID = conn.ID
		if err := repositories.NewSalesOrderRepo(db).Update(ctx, orderID, map[string]any{
			"currency_code": "EUR", "total_minor_units": 3270, "payment_method": "mollie_wc_gateway_ideal", "date_paid": paid,
		}); err != nil {
			return err
		}
		if err := repositories.NewSalesOrderLineItemRepo(db).Update(ctx, lineID, map[string]any{"channel_line_id": "12"}); err != nil {
			return err
		}
		if err := repositories.NewWooRefundMethodRepo(db).Save(ctx, []omsDomain.WooRefundMethod{
			{PaymentMethod: "mollie_wc_gateway_ideal", Mode: omsDomain.WooRefundThroughGateway, RecheckAfterHours: 48},
		}); err != nil {
			return err
		}
		return appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)).Record(ctx, integrationsDomain.SalesOrderOriginInput{
			TenantID: tenant.IDFromContext(ctx), SalesOrderID: orderID, Origin: integrationsDomain.OriginWooCommerce,
			ConnectionID: &connID, ExternalOrderID: "1234", CreatedAt: now,
		})
	}))
	// The shop answers on loopback: allowed here, as an operator would a
	// private address.
	routes := refundroutes.New(db, secret, woocommerce.NewFactoryWithPolicy(netguard.NewPolicy([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")})))
	order := readWooRefundOrder(t, db, ctx, orderID)
	key, err := routes.RouteKeyFor(ctx, order)
	require.NoError(t, err)
	require.Equal(t, appchannels.WooRefundRouteKey, key, "a paid shop order goes through the shop")

	pending := pendingDispatchRefund(orderID, lineID, time.Now().Add(-time.Minute))
	pending.Route, pending.Reason = key, "out of stock"
	created, _ := createRefund(t, db, ctx, pending)
	d := appoms.NewRefundDispatcher(appoms.RefundDispatchDeps{
		DB: db, Refunds: repositories.NewSalesOrderRefundRepo(db), Orders: repositories.NewSalesOrderRepo(db),
		LineItems: repositories.NewSalesOrderLineItemRepo(db), Outbox: repositories.NewOutboxRepository(db), Routes: routes,
	})

	before := time.Now()
	require.NoError(t, d.Run(context.Background()))
	require.NoError(t, d.Run(context.Background()))

	sent := shop.sent()
	require.Len(t, sent, 1, "one refund sent")
	assert.Equal(t, "5.45", sent[0]["amount"])
	assert.Equal(t, "out of stock", sent[0]["reason"])
	assert.Equal(t, true, sent[0]["api_refund"])
	assert.Equal(t, false, sent[0]["api_restock"], "WooCommerce stock does not change")
	assert.Equal(t, []any{map[string]any{"key": "commerceos_refund_id", "value": created.ID}}, sent[0]["meta_data"])
	assert.Equal(t, []any{map[string]any{"id": float64(12), "quantity": float64(1), "refund_total": 4.5,
		"refund_tax": []any{map[string]any{"id": float64(3), "refund_total": 0.95}}}}, sent[0]["line_items"])
	refunds := listRefunds(t, db, ctx, orderID)
	require.Len(t, refunds, 1)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, refunds[0].DispatchState)
	assert.Equal(t, omsDomain.RefundStatePaid, refunds[0].State)
	assert.Equal(t, fmt.Sprintf("%s:901", connID), refunds[0].ChannelRefundReference)
	require.NotNil(t, refunds[0].RecheckDueAt, "read again the method's 48 hours later")
	assert.WithinRange(t, *refunds[0].RecheckDueAt, before.Add(48*time.Hour), time.Now().Add(48*time.Hour))
	assert.Nil(t, refunds[0].RecheckedAt)
	assert.Equal(t, omsDomain.SalesOrderStatusPartiallyRefunded, readWooRefundOrder(t, db, ctx, orderID).Status)
}

func readWooRefundOrder(t *testing.T, db *gorm.DB, ctx context.Context, id string) omsDomain.SalesOrder {
	t.Helper()
	var out *omsDomain.SalesOrder
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		out, err = repositories.NewSalesOrderRepo(db).FindByID(ctx, id)
		return err
	}))
	return *out
}
