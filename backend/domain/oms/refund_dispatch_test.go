package oms_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type fakeRoute struct {
	key string
	can bool
	err error
}

func (f fakeRoute) Key() string { return f.key }
func (f fakeRoute) CanRefund(_ context.Context, _ omsDomain.SalesOrder) (bool, error) {
	return f.can, f.err
}
func (fakeRoute) ReadRefunds(_ context.Context, _ omsDomain.SalesOrder) (omsDomain.ChannelRefunds, error) {
	return omsDomain.ChannelRefunds{}, nil
}
func (fakeRoute) Refund(_ context.Context, _ omsDomain.SalesOrder, _ omsDomain.SalesOrderRefund) (omsDomain.ChannelRefund, error) {
	return omsDomain.ChannelRefund{}, nil
}

func TestRefundRoutes_theFirstRouteThatCanRefundTheOrderIsItsRoute(t *testing.T) {
	routes := omsDomain.RefundRoutes{fakeRoute{key: "woocommerce"}, fakeRoute{key: "stripe", can: true}, fakeRoute{key: "revolut", can: true}}

	ctx := context.Background()
	r, ok, err := routes.RouteFor(ctx, omsDomain.SalesOrder{})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "stripe", r.Key())
	key, err := routes.RouteKeyFor(ctx, omsDomain.SalesOrder{})
	require.NoError(t, err)
	assert.Equal(t, "stripe", key)

	_, ok, err = omsDomain.RefundRoutes{fakeRoute{key: "woocommerce"}}.RouteFor(ctx, omsDomain.SalesOrder{})
	require.NoError(t, err)
	assert.False(t, ok, "no route: by hand")
	key, err = omsDomain.RefundRoutes{}.RouteKeyFor(ctx, omsDomain.SalesOrder{})
	require.NoError(t, err)
	assert.Equal(t, "", key)

	byKey, ok := routes.ByKey("revolut")
	require.True(t, ok)
	assert.Equal(t, "revolut", byKey.Key())
	_, ok = routes.ByKey("")
	assert.False(t, ok)
}

// A route that can't tell (its lookup failed) is not "no route": the
// order would wrongly become by hand, or go to a later route.
func TestRefundRoutes_aRouteThatCannotTellIsAnError(t *testing.T) {
	routes := omsDomain.RefundRoutes{fakeRoute{key: "woocommerce", err: errors.New("db down")}, fakeRoute{key: "stripe", can: true}}

	_, ok, err := routes.RouteFor(context.Background(), omsDomain.SalesOrder{})
	assert.Error(t, err)
	assert.False(t, ok)
	key, err := routes.RouteKeyFor(context.Background(), omsDomain.SalesOrder{})
	assert.Error(t, err)
	assert.Empty(t, key)
}

func TestRefundRefused(t *testing.T) {
	reason, ok := omsDomain.RefundRefused(fmt.Errorf("stripe: %w", &omsDomain.RefundRefusedError{Reason: "amount too large"}))
	assert.True(t, ok)
	assert.Equal(t, "amount too large", reason)
	_, ok = omsDomain.RefundRefused(errors.New("timeout"))
	assert.False(t, ok, "anything else is unclear")
}

func TestSalesOrderRefund_IdempotencyKeyChangesOnlyOnTryAgain(t *testing.T) {
	r := omsDomain.SalesOrderRefund{ID: "r1"}
	first := r.IdempotencyKey()
	r.Attempts = 3
	assert.Equal(t, first, r.IdempotencyKey(), "a retry after a timeout is deduplicated by the provider")
	r.Retries = 1
	assert.NotEqual(t, first, r.IdempotencyKey())
}

func TestSalesOrderRefund_Dispatch(t *testing.T) {
	assert.Equal(t, omsDomain.DispatchPaidByHand, omsDomain.SalesOrderRefund{State: omsDomain.RefundStatePaid, DispatchState: omsDomain.DispatchCheckByHand}.Dispatch(),
		"marked paid by a release without dispatch states")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, omsDomain.SalesOrderRefund{State: omsDomain.RefundStatePaid, DispatchState: omsDomain.DispatchPaidAutomatically}.Dispatch())
	assert.Equal(t, omsDomain.DispatchNotNeeded, omsDomain.SalesOrderRefund{State: omsDomain.RefundStateDismissed}.Dispatch())
	assert.Equal(t, omsDomain.DispatchCheckByHand, omsDomain.SalesOrderRefund{State: omsDomain.RefundStateOpen}.Dispatch())
	assert.Equal(t, omsDomain.DispatchCheckByHand, omsDomain.SalesOrderRefund{State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchPaidByHand}.Dispatch())
	assert.Equal(t, omsDomain.DispatchFailed, omsDomain.SalesOrderRefund{State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchFailed}.Dispatch())
}

func TestSalesOrderRefund_CanTryAgain(t *testing.T) {
	failed := omsDomain.SalesOrderRefund{State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchFailed, Route: "stripe"}
	assert.True(t, failed.CanTryAgain())
	failed.Route = ""
	assert.False(t, failed.CanTryAgain(), "no route to send it through")

	check := omsDomain.SalesOrderRefund{State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchCheckByHand, Route: "stripe"}
	for outcome, want := range map[omsDomain.CheckOutcome]bool{
		omsDomain.CheckNoneFound: true, omsDomain.CheckCandidate: true, omsDomain.CheckUnreachable: false, omsDomain.CheckUnclear: false,
		omsDomain.CheckTooSoon: false, omsDomain.CheckNeverSent: false, omsDomain.CheckAmountDiffers: false, omsDomain.CheckNotPaid: false,
	} {
		check.CheckOutcome = outcome
		assert.Equal(t, want, check.CanTryAgain(), outcome)
	}
	for _, s := range []omsDomain.DispatchState{omsDomain.DispatchPending, omsDomain.DispatchByHand, omsDomain.DispatchNotNeeded} {
		assert.False(t, omsDomain.SalesOrderRefund{State: omsDomain.RefundStateOpen, DispatchState: s, Route: "stripe"}.CanTryAgain(), s)
	}
	paid := omsDomain.SalesOrderRefund{State: omsDomain.RefundStatePaid, DispatchState: omsDomain.DispatchPaidAutomatically, Route: "stripe"}
	assert.False(t, paid.CanTryAgain())
}

func TestSalesOrderRefund_InFlight(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	later, earlier := now.Add(time.Minute), now.Add(-time.Minute)
	assert.True(t, omsDomain.SalesOrderRefund{ClaimedUntil: &later}.InFlight(now))
	assert.False(t, omsDomain.SalesOrderRefund{ClaimedUntil: &earlier}.InFlight(now), "a worker that died lets go")
	assert.False(t, omsDomain.SalesOrderRefund{}.InFlight(now))
}

func TestSalesOrderRefund_MarkPaidIsPaidByHand(t *testing.T) {
	later := time.Now().Add(time.Minute)
	r := omsDomain.SalesOrderRefund{State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchFailed, ClaimedUntil: &later, ClaimToken: "x"}
	require.True(t, r.MarkPaid(omsDomain.RefundPayment{PaidOn: time.Now()}))
	assert.Equal(t, omsDomain.DispatchPaidByHand, r.DispatchState)
	assert.Nil(t, r.ClaimedUntil)
	assert.Empty(t, r.ClaimToken)
}

func TestValidateDispatchNote(t *testing.T) {
	_, err := omsDomain.ValidateDispatchNote("  ")
	assert.ErrorIs(t, err, omsDomain.ErrRefundNoteRequired)
	_, err = omsDomain.ValidateDispatchNote(strings.Repeat("x", 501))
	assert.ErrorIs(t, err, omsDomain.ErrRefundNoteTooLong)
	note, err := omsDomain.ValidateDispatchNote(" customer took another product ")
	require.NoError(t, err)
	assert.Equal(t, "customer took another product", note)
}
