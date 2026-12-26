//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// countingRoute is a made-up payment route that pays every request it
// gets once per idempotency key, and counts them.
type countingRoute struct {
	mu      sync.Mutex
	calls   int
	refunds []omsDomain.ChannelRefund
	keys    map[string]omsDomain.ChannelRefund
}

func (r *countingRoute) Key() string                           { return "stripe" }
func (r *countingRoute) CanRefund(_ context.Context, o omsDomain.SalesOrder) (bool, error) {
	return o.PaymentExternalID != "", nil
}
func (r *countingRoute) ReadRefunds(context.Context, omsDomain.SalesOrder) (omsDomain.ChannelRefunds, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	paid := int64(3270)
	return omsDomain.ChannelRefunds{PaidMinorUnits: &paid, CurrencyCode: "EUR", Refunds: append([]omsDomain.ChannelRefund(nil), r.refunds...)}, nil
}

func (r *countingRoute) Refund(_ context.Context, _ omsDomain.SalesOrder, refund omsDomain.SalesOrderRefund) (omsDomain.ChannelRefund, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if got, ok := r.keys[refund.IdempotencyKey()]; ok {
		return got, nil
	}
	cr := omsDomain.ChannelRefund{Reference: fmt.Sprintf("re_%d", len(r.refunds)+1), OurRefundID: refund.ID,
		AmountMinorUnits: refund.AmountMinorUnits, CurrencyCode: refund.CurrencyCode, Status: omsDomain.ChannelRefundPaid}
	r.refunds = append(r.refunds, cr)
	r.keys[refund.IdempotencyKey()] = cr
	return cr, nil
}

func (r *countingRoute) paid() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	var sum int64
	for _, cr := range r.refunds {
		sum += cr.AmountMinorUnits
	}
	return sum
}

func seedOnlinePaidOrder(t *testing.T, db *gorm.DB, ctx context.Context) (orderID, lineID string) {
	t.Helper()
	orderID, lineID = seedRefundOrder(t, db, ctx)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewSalesOrderRepo(db).Update(ctx, orderID, map[string]any{
			"currency_code": "EUR", "total_minor_units": 3270, "payment_provider": "stripe", "payment_external_id": "pi_1",
		})
	}))
	return orderID, lineID
}

func newIntegrationDispatcher(db *gorm.DB, route omsDomain.RefundRoute) *appoms.RefundDispatcher {
	return appoms.NewRefundDispatcher(appoms.RefundDispatchDeps{
		DB: db, Refunds: repositories.NewSalesOrderRefundRepo(db), Orders: repositories.NewSalesOrderRepo(db),
		LineItems: repositories.NewSalesOrderLineItemRepo(db), Outbox: repositories.NewOutboxRepository(db),
		Routes: omsDomain.RefundRoutes{route},
	})
}

// Two scheduler instances run the job at the same moment over the real
// database: every refund is paid once, and the order ends up recorded.
func TestRefundDispatcher_Integration_twoSchedulersPayEachRefundOnce(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedOnlinePaidOrder(t, db, ctx)
	for i := 0; i < 3; i++ {
		createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, time.Now().Add(time.Duration(i-3)*time.Minute)))
	}
	route := &countingRoute{keys: map[string]omsDomain.ChannelRefund{}}
	a, b := newIntegrationDispatcher(db, route), newIntegrationDispatcher(db, route)

	for round := 0; round < 3; round++ { // one refund per order at a time
		var wg sync.WaitGroup
		for _, d := range []*appoms.RefundDispatcher{a, b} {
			wg.Add(1)
			go func(d *appoms.RefundDispatcher) {
				defer wg.Done()
				assert.NoError(t, d.Run(context.Background()))
			}(d)
		}
		wg.Wait()
	}

	assert.Equal(t, 3, route.calls, "each refund sent once")
	assert.Equal(t, int64(3*545), route.paid())
	for _, r := range listRefunds(t, db, ctx, orderID) {
		assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.DispatchState, r.ID)
		assert.Equal(t, omsDomain.RefundStatePaid, r.State)
		assert.NotEmpty(t, r.ChannelRefundReference)
		assert.Empty(t, r.ClaimToken)
	}
}
