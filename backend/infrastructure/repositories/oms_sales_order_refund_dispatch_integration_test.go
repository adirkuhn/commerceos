//go:build integration

package repositories_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func pendingDispatchRefund(orderID, lineID string, createdAt time.Time) omsDomain.SalesOrderRefund {
	return omsDomain.SalesOrderRefund{
		SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B", Quantity: 1, AmountMinorUnits: 545,
		CurrencyCode: "EUR", State: omsDomain.RefundStateOpen, Route: "stripe", DispatchState: omsDomain.DispatchPending, CreatedAt: createdAt,
	}
}

func claimNext(t *testing.T, db *gorm.DB, now time.Time, token string) *omsDomain.SalesOrderRefund {
	t.Helper()
	var out *omsDomain.SalesOrderRefund
	err := tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		var err error
		out, err = repositories.NewSalesOrderRefundRepo(db).ClaimNext(ctx, now, now.Add(10*time.Minute), token)
		return err
	})
	require.NoError(t, err)
	return out
}

func saveDispatch(t *testing.T, db *gorm.DB, ctx context.Context, r omsDomain.SalesOrderRefund) error {
	t.Helper()
	return tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewSalesOrderRefundRepo(db).SaveDispatch(ctx, r)
	})
}

func TestSalesOrderRefundDispatch_Integration_newColumnsRoundTrip(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)

	legacy, _ := createRefund(t, db, ctx, omsDomain.SalesOrderRefund{SalesOrderID: orderID, LineItemID: &lineID, ItemName: "Product B",
		Quantity: 1, AmountMinorUnits: 545, CurrencyCode: "EUR"})
	assert.Equal(t, omsDomain.DispatchCheckByHand, legacy.DispatchState, "recorded without a route decision: never sent by itself")
	assert.Equal(t, omsDomain.CheckNeverSent, legacy.CheckOutcome)

	r, _ := createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, time.Now()))
	now := time.Now().UTC().Truncate(time.Microsecond)
	amount := int64(545)
	r.DispatchState, r.Attempts, r.Retries, r.LastAttemptAt, r.LastCheckedAt = omsDomain.DispatchCheckByHand, 2, 1, &now, &now
	r.CheckOutcome, r.ChannelRefundReference, r.ChannelAmountMinorUnits = omsDomain.CheckCandidate, "re_1", &amount
	r.IgnoredChannelRefunds, r.DispatchNote = []string{"wc_7", `with "quote"`}, "why"
	r.SetLastError("stripe: timeout")
	require.NoError(t, saveDispatch(t, db, ctx, r))

	got := listRefunds(t, db, ctx, orderID)
	require.Len(t, got, 2)
	saved := got[1]
	assert.Equal(t, "stripe", saved.Route)
	assert.Equal(t, omsDomain.DispatchCheckByHand, saved.DispatchState)
	assert.Equal(t, 2, saved.Attempts)
	assert.Equal(t, 1, saved.Retries)
	assert.Equal(t, "stripe: timeout", saved.LastError)
	assert.Equal(t, omsDomain.CheckCandidate, saved.CheckOutcome)
	assert.Equal(t, "re_1", saved.ChannelRefundReference)
	assert.Equal(t, &amount, saved.ChannelAmountMinorUnits)
	assert.Equal(t, []string{"wc_7", `with "quote"`}, saved.IgnoredChannelRefunds)
	assert.Equal(t, "why", saved.DispatchNote)
	require.NotNil(t, saved.LastAttemptAt)
	assert.True(t, now.Equal(*saved.LastAttemptAt))
}

func TestSalesOrderRefundDispatch_Integration_ClaimNextHoldsTheOldestDuePendingRefund(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	orderA, lineA := seedRefundOrder(t, db, ctxA)
	orderB, lineB := seedRefundOrder(t, db, ctxB)
	now := time.Now()

	byHand := pendingDispatchRefund(orderA, lineA, now.Add(-3*time.Hour))
	byHand.DispatchState = omsDomain.DispatchByHand
	createRefund(t, db, ctxA, byHand)
	later := pendingDispatchRefund(orderA, lineA, now.Add(-2*time.Hour))
	later.NotBefore = ptrTimeRepo(now.Add(time.Hour))
	createRefund(t, db, ctxA, later)
	oldest, _ := createRefund(t, db, ctxB, pendingDispatchRefund(orderB, lineB, now.Add(-time.Hour)))
	next, _ := createRefund(t, db, ctxA, pendingDispatchRefund(orderA, lineA, now.Add(-time.Minute)))

	first := claimNext(t, db, now, "w1")
	require.NotNil(t, first)
	assert.Equal(t, oldest.ID, first.ID, "across shops, oldest first; not one waiting for NotBefore")
	assert.Equal(t, "w1", first.ClaimToken)
	assert.NotEmpty(t, first.TenantID)

	second := claimNext(t, db, now, "w2")
	require.NotNil(t, second)
	assert.Equal(t, next.ID, second.ID, "a held refund is not taken again")

	assert.Nil(t, claimNext(t, db, now, "w3"), "none left: the other is by hand, the last waits")
	again := claimNext(t, db, now.Add(11*time.Minute), "w4")
	require.NotNil(t, again, "a worker that died lets go once its hold ends")
	assert.Equal(t, oldest.ID, again.ID)
}

func TestSalesOrderRefundDispatch_Integration_oneRefundOfAnOrderIsHeldAtATime(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	now := time.Now()
	createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, now.Add(-2*time.Minute)))
	createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, now.Add(-time.Minute)))

	require.NotNil(t, claimNext(t, db, now, "w1"))
	assert.Nil(t, claimNext(t, db, now, "w2"), "the order's other refund waits until the first is done")
}

func TestSalesOrderRefundDispatch_Integration_twoWorkersAtTheSameMomentNeverGetTheSameRefund(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	now := time.Now()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	for i := 0; i < 5; i++ {
		orderID, lineID := seedRefundOrderWith(t, db, ctx, skuID, warehouseID)
		createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, now.Add(-time.Duration(i)*time.Minute)))
	}

	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				var got *omsDomain.SalesOrderRefund
				err := tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
					var err error
					got, err = repositories.NewSalesOrderRefundRepo(db).ClaimNext(ctx, now, now.Add(10*time.Minute), uuid.NewString())
					return err
				})
				if err != nil || got == nil {
					return
				}
				mu.Lock()
				seen[got.ID]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	assert.Len(t, seen, 5)
	for id, n := range seen {
		assert.Equal(t, 1, n, id)
	}
}

func TestSalesOrderRefundDispatch_Integration_aChannelRefundIsLinkedToOneRefundOnly(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, ctxOther := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	otherOrder, otherLine := seedRefundOrder(t, db, ctxOther)
	a, _ := createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, time.Now()))
	b, _ := createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, time.Now()))
	other, _ := createRefund(t, db, ctxOther, pendingDispatchRefund(otherOrder, otherLine, time.Now()))

	a.ChannelRefundReference = "re_1"
	require.NoError(t, saveDispatch(t, db, ctx, a))

	var linked bool
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		linked, err = repositories.NewSalesOrderRefundRepo(db).ReferenceLinked(ctx, "stripe", "re_1", b.ID)
		return err
	}))
	assert.True(t, linked)

	b.ChannelRefundReference = "re_1"
	assert.ErrorIs(t, saveDispatch(t, db, ctx, b), omsDomain.ErrRefundReferenceLinked, "the database holds it")

	b.Route = "woocommerce"
	assert.NoError(t, saveDispatch(t, db, ctx, b), "references are unique within a route")
	other.ChannelRefundReference = "re_1"
	assert.NoError(t, saveDispatch(t, db, ctxOther, other), "and within a shop")
}

func TestSalesOrderRefundDispatch_Integration_RLSKeepsShopsApart(t *testing.T) {
	t.Parallel()
	superDB, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	orderID, lineID := seedRefundOrder(t, superDB, ctxA)
	r, _ := createRefund(t, superDB, ctxA, pendingDispatchRefund(orderID, lineID, time.Now()))

	r.DispatchState = omsDomain.DispatchFailed
	assert.ErrorIs(t, saveDispatch(t, db, ctxB, r), omsDomain.ErrSalesOrderRefundNotFound, "another shop can't change it")

	var held *omsDomain.SalesOrderRefund
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		var err error
		held, err = repositories.NewSalesOrderRefundRepo(db).ClaimNext(ctx, time.Now(), time.Now().Add(time.Minute), "w")
		return err
	}))
	assert.Nil(t, held, "another shop's worker context can't take it")

	require.NoError(t, saveDispatch(t, db, ctxA, r), "its own shop can")
}

func TestSalesOrderRefundDispatch_Integration_DueForCheck(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)
	now := time.Now()

	mk := func(outcome omsDomain.CheckOutcome, attempts int, checked *time.Time) omsDomain.SalesOrderRefund {
		r, _ := createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, now))
		r.DispatchState, r.CheckOutcome, r.Attempts, r.LastCheckedAt = omsDomain.DispatchCheckByHand, outcome, attempts, checked
		require.NoError(t, saveDispatch(t, db, ctx, r))
		return r
	}
	due := mk(omsDomain.CheckUnclear, 1, nil)
	mk(omsDomain.CheckNeverSent, 0, nil)                // old refund: never read by itself
	mk(omsDomain.CheckCandidate, 1, nil)                // waits for staff
	mk(omsDomain.CheckUnreachable, 1, ptrTimeRepo(now)) // read just now
	stale := mk(omsDomain.CheckTooSoon, 1, ptrTimeRepo(now.Add(-time.Hour)))

	var got []omsDomain.SalesOrderRefund
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		var err error
		got, err = repositories.NewSalesOrderRefundRepo(db).DueForCheck(ctx, now.Add(-time.Minute), 10)
		return err
	}))
	ids := []string{}
	for _, r := range got {
		ids = append(ids, r.ID)
	}
	assert.Equal(t, []string{due.ID, stale.ID}, ids)
}

func ptrTimeRepo(t time.Time) *time.Time { return &t }

// Staff's choice how to send a refund is stored, claimed with it, and
// cleared again; the database holds only the known modes.
func TestSalesOrderRefundDispatch_Integration_sendModeRoundTrip(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	orderID, lineID := seedRefundOrder(t, db, ctx)

	r, _ := createRefund(t, db, ctx, pendingDispatchRefund(orderID, lineID, time.Now()))
	assert.Empty(t, listRefunds(t, db, ctx, orderID)[0].SendMode, "NULL: staff did not choose")

	r.SendMode = omsDomain.RefundSendRecordOnly
	require.NoError(t, saveDispatch(t, db, ctx, r))
	assert.Equal(t, omsDomain.RefundSendRecordOnly, listRefunds(t, db, ctx, orderID)[0].SendMode)

	var locked *omsDomain.SalesOrderRefund
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		locked, err = repositories.NewSalesOrderRefundRepo(db).FindForUpdate(ctx, orderID, r.ID)
		return err
	}))
	assert.Equal(t, omsDomain.RefundSendRecordOnly, locked.SendMode)

	r.SendMode = ""
	require.NoError(t, saveDispatch(t, db, ctx, r))
	assert.Empty(t, listRefunds(t, db, ctx, orderID)[0].SendMode)

	r.SendMode = "by_hand"
	assert.Error(t, saveDispatch(t, db, ctx, r), "the database holds only gateway or record")
}
