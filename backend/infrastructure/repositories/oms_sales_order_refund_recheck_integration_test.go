//go:build integration

package repositories_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func claimRechecks(t *testing.T, db *gorm.DB, now time.Time, token string) []omsDomain.SalesOrderRefund {
	t.Helper()
	var out []omsDomain.SalesOrderRefund
	err := tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		var err error
		out, err = repositories.NewSalesOrderRefundRepo(db).ClaimRechecks(ctx, now, now.Add(10*time.Minute), token, 1000)
		return err
	})
	require.NoError(t, err)
	return out
}

func idsOf(rs []omsDomain.SalesOrderRefund, want map[string]bool) []string {
	var out []string
	for _, r := range rs {
		if want[r.ID] {
			out = append(out, r.ID)
		}
	}
	return out
}

// paidWithRecheck is a refund paid automatically, due to be read again at due.
func paidWithRecheck(t *testing.T, db *gorm.DB, ctx context.Context, orderID, lineID string, due time.Time) omsDomain.SalesOrderRefund {
	t.Helper()
	r, _ := createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, time.Now()))
	paidOn := time.Now().UTC().Truncate(24 * time.Hour)
	r.State, r.PaidOn, r.DispatchState = omsDomain.RefundStatePaid, &paidOn, omsDomain.DispatchPaidAutomatically
	r.Route, r.ChannelRefundReference = "woocommerce", "conn-1:"+r.ID
	r.RecheckDueAt = &due
	require.NoError(t, saveDispatch(t, db, ctx, r))
	return r
}

func TestSalesOrderRefundRecheck_Integration_columnsAndDisappearedRoundTrip(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	due := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Microsecond)
	r := paidWithRecheck(t, db, ctx, orderID, lineID, due)

	saved := listRefunds(t, db, ctx, orderID)[0]
	require.NotNil(t, saved.RecheckDueAt)
	assert.True(t, due.Equal(*saved.RecheckDueAt))
	assert.Nil(t, saved.RecheckedAt)

	now := time.Now().UTC().Truncate(time.Microsecond)
	r.MarkDisappeared(now)
	require.NoError(t, saveDispatch(t, db, ctx, r), "the database takes the disappeared outcome")

	saved = listRefunds(t, db, ctx, orderID)[0]
	assert.Equal(t, omsDomain.CheckDisappeared, saved.CheckOutcome)
	assert.Equal(t, omsDomain.RefundStateOpen, saved.State)
	require.NotNil(t, saved.RecheckedAt)
	assert.True(t, now.Equal(*saved.RecheckedAt))
}

func TestSalesOrderRefundRecheck_Integration_ClaimRechecksTakesTheDueOnesAcrossShopsOnce(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	orderA, lineA := seedRefundOrder(t, db, ctxA)
	orderB, lineB := seedRefundOrder(t, db, ctxB)
	now := time.Now().UTC()

	dueA := paidWithRecheck(t, db, ctxA, orderA, lineA, now.Add(-time.Hour))
	dueB := paidWithRecheck(t, db, ctxB, orderB, lineB, now.Add(-2*time.Hour))
	notYet := paidWithRecheck(t, db, ctxA, orderA, lineA, now.Add(time.Hour))
	checked := paidWithRecheck(t, db, ctxA, orderA, lineA, now.Add(-time.Hour))
	checked.MarkRechecked(now)
	require.NoError(t, saveDispatch(t, db, ctxA, checked))
	byHand := paidWithRecheck(t, db, ctxB, orderB, lineB, now.Add(-time.Hour))
	byHand.DispatchState = omsDomain.DispatchPaidByHand
	require.NoError(t, saveDispatch(t, db, ctxB, byHand))
	ours := map[string]bool{dueA.ID: true, dueB.ID: true, notYet.ID: true, checked.ID: true, byHand.ID: true}

	first := claimRechecks(t, db, now, "w1")
	assert.Equal(t, []string{dueB.ID, dueA.ID}, idsOf(first, ours), "due across shops, soonest first; not one not due, read again or paid by hand")
	for _, r := range first {
		if ours[r.ID] {
			assert.Equal(t, "w1", r.ClaimToken)
			assert.NotEmpty(t, r.TenantID)
		}
	}
	assert.Empty(t, idsOf(claimRechecks(t, db, now, "w2"), ours), "held ones are not taken again")
	assert.Len(t, idsOf(claimRechecks(t, db, now.Add(11*time.Minute), "w3"), ours), 2, "a worker that died lets go once its hold ends")
}

func TestSalesOrderRefundRecheck_Integration_twoWorkersAtOnceNeverTakeTheSameRefund(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	now := time.Now().UTC()
	ours := map[string]bool{}
	for i := 0; i < 5; i++ {
		ours[paidWithRecheck(t, db, ctx, orderID, lineID, now.Add(-time.Duration(i+1)*time.Minute)).ID] = true
	}

	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for _, token := range []string{"a", "b", "c"} {
		wg.Add(1)
		go func(token string) {
			defer wg.Done()
			for _, id := range idsOf(claimRechecks(t, db, now, token), ours) {
				mu.Lock()
				seen[id]++
				mu.Unlock()
			}
		}(token)
	}
	wg.Wait()

	assert.Len(t, seen, 5)
	for id, n := range seen {
		assert.Equal(t, 1, n, "refund %s taken once", id)
	}
}
