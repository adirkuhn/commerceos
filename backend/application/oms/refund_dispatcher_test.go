package oms_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The made-up order of #295: €32.70 paid online through CommerceOS's own
// Stripe connection; Product B (€5.45) refunded in packing.
type dispatchFixture struct {
	t       *testing.T
	store   *fakeRefundStore
	orders  *fakeDispatchOrders
	channel *fakeChannel
	outbox  *syncOutbox
	now     time.Time
	d       *appoms.RefundDispatcher
}

var dispatchStart = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

func dispatchRefund(id string, amount int64, createdAt time.Time) omsDomain.SalesOrderRefund {
	li := "li-b"
	return omsDomain.SalesOrderRefund{ID: id, TenantID: "tenant-1", SalesOrderID: "order-1", LineItemID: &li, ItemName: "Product B",
		Quantity: 1, AmountMinorUnits: amount, CurrencyCode: "EUR", State: omsDomain.RefundStateOpen, Reason: "out of stock",
		Route: "stripe", DispatchState: omsDomain.DispatchPending, CreatedAt: createdAt}
}

func newDispatchFixture(t *testing.T, refunds ...omsDomain.SalesOrderRefund) *dispatchFixture {
	f := &dispatchFixture{
		t: t, store: newFakeRefundStore(refunds...), channel: newFakeChannel(), outbox: &syncOutbox{}, now: dispatchStart,
		orders: &fakeDispatchOrders{orders: map[string]*omsDomain.SalesOrder{"order-1": {
			ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing, TotalMinorUnits: 3270, CurrencyCode: "EUR",
			PaymentProvider: "stripe", PaymentExternalID: "pi_1",
		}}},
	}
	f.d = appoms.NewRefundDispatcher(appoms.RefundDispatchDeps{
		DB: newMockGormDBN(t, 400), Refunds: f.store, Orders: f.orders, LineItems: fakeLineItems{}, Outbox: f.outbox,
		Routes: omsDomain.RefundRoutes{f.channel},
	}).WithClock(func() time.Time { return f.now })
	return f
}

func (f *dispatchFixture) run() {
	f.t.Helper()
	require.NoError(f.t, f.d.Run(context.Background()))
}

func (f *dispatchFixture) later(d time.Duration) { f.now = f.now.Add(d) }

func staffCtx() context.Context { return tenant.WithTenantID(context.Background(), "tenant-1") }

// assertNeverTwice holds the rules of #295 after every test: money paid
// back is never more than the customer paid, each refund is paid at most
// once, the refunds paid automatically are the money that left the
// channel, and none disappears.
func (f *dispatchFixture) assertNeverTwice() {
	f.t.Helper()
	assert.LessOrEqual(f.t, f.channel.moneyLeft(""), int64(3270), "never more than was paid")
	var auto int64
	for id := range f.store.refunds {
		r := f.store.get(id)
		left := f.channel.moneyLeftFor(r)
		assert.LessOrEqual(f.t, left, r.AmountMinorUnits, "refund %s paid at most once", id)
		if r.Dispatch() == omsDomain.DispatchPaidAutomatically {
			auto += r.AmountMinorUnits
			assert.Equal(f.t, r.AmountMinorUnits, left, "refund %s paid automatically is money that left", id)
		}
		assert.Contains(f.t, omsDomain.DispatchStates(), r.Dispatch(), "every refund is in a known state")
	}
	assert.LessOrEqual(f.t, auto, f.channel.moneyLeft(""))
}

// Core case 1.
func TestRefundDispatch_happyFlow(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))

	f.run()

	r := f.store.get("r1")
	assert.Equal(t, int64(545), f.channel.moneyLeft("r1"), "the channel paid 5.45 once")
	assert.Equal(t, 1, f.channel.calls)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.DispatchState)
	assert.Equal(t, omsDomain.RefundStatePaid, r.State)
	assert.Equal(t, "re_1", r.ChannelRefundReference)
	assert.Equal(t, "re_1", r.Reference)
	require.NotNil(t, r.PaidOn)
	assert.Equal(t, 1, r.Attempts)
	assert.Empty(t, r.ClaimToken)
	assert.Equal(t, omsDomain.SalesOrderStatusPartiallyRefunded, f.orders.orders["order-1"].Status)
	assert.Equal(t, 1, f.outbox.count("oms.sales_order_refund.sent"))
	assert.Equal(t, 1, f.outbox.count("oms.sales_order_refund.paid"), "part 1 records the negative payment from it")
	assert.Equal(t, 1, f.outbox.count("payments.refund.issued"), "the customer hears of it once it is confirmed")
	f.assertNeverTwice()
}

// #342: the customer's message names the refund and what is left of the
// order; paying back the rest makes it a full refund.
func TestRefundDispatch_tellsWhatIsLeft(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart), dispatchRefund("r2", 2725, dispatchStart))

	f.run()

	assert.Equal(t, 2, f.outbox.count("payments.refund.issued"), "one per refund")
	last := f.outbox.last("payments.refund.issued")
	require.NotNil(t, last)
	assert.Equal(t, float64(3270), last["refunded_total_minor_units"])
	assert.Equal(t, float64(0), last["remaining_minor_units"])
	assert.Equal(t, true, last["full"], "the whole order of 32.70 is paid back")
	assert.Contains(t, []any{"r1", "r2"}, last["refund_id"])
	assert.Equal(t, "EUR", last["currency_code"])
}

// Core case 2.
func TestRefundDispatch_neverMoreThanIsLeft(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.adminRefund("re_admin", 3000) // made in the channel's admin

	f.run()

	r := f.store.get("r1")
	assert.Zero(t, f.channel.calls, "the channel is not called")
	assert.Equal(t, omsDomain.DispatchFailed, r.DispatchState)
	assert.Contains(t, r.LastError, "2.70 EUR")
	assert.True(t, f.orders.orders["order-1"].NeedsManualRefundReview, "in the list")
	assert.Equal(t, 1, f.outbox.count("payments.refund.manual_review_required"))
	f.assertNeverTwice()
}

// Core case 3: the same job delivered twice, one after the other.
func TestRefundDispatch_aSecondRunSendsNothing(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.run()
	f.later(time.Hour)
	f.run()
	assert.Equal(t, 1, f.channel.calls)
	f.assertNeverTwice()
}

// Core case 3: two workers take the same refunds at the same moment.
func TestRefundDispatch_twoWorkersAtOnceThePaysOnce(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart), dispatchRefund("r2", 545, dispatchStart.Add(time.Second)))
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.NoError(t, f.d.Run(context.Background()))
		}()
	}
	wg.Wait()
	f.run() // whatever one worker left for the order's next refund

	assert.Equal(t, int64(545), f.channel.moneyLeft("r1"))
	assert.Equal(t, int64(545), f.channel.moneyLeft("r2"), "two refunds of the same amount: both paid, once each")
	assert.Equal(t, 2, f.channel.calls)
	f.assertNeverTwice()
}

// Case 4: connection lost after the channel paid -- checked, matched,
// nothing sent.
func TestRefundDispatch_aTimeoutAfterTheChannelPaidIsMatchedNotSentAgain(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.mode = channelPaysThenTimout

	f.run()
	r := f.store.get("r1")
	require.Equal(t, omsDomain.DispatchCheckByHand, r.DispatchState, "unclear: not simply sent again")
	assert.Equal(t, omsDomain.CheckUnclear, r.CheckOutcome)
	assert.Contains(t, r.LastError, "connection reset", "the channel's answer is kept")
	assert.Zero(t, f.outbox.count("payments.refund.issued"), "no refund issued message while unclear")

	f.channel.mode = channelPays
	f.later(16 * time.Minute)
	f.run() // the job reads unclear ones again

	r = f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.DispatchState)
	assert.Equal(t, 1, f.channel.calls)
	assert.Equal(t, int64(545), f.channel.moneyLeft(""))
	f.assertNeverTwice()
}

// Case 4: connection lost before the channel got the request -- checked,
// sent again after "Try again", paid once.
func TestRefundDispatch_aTimeoutBeforeTheChannelGotItIsSentAgainOnlyAfterTheWaitAndTryAgain(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.mode = channelTimesOut
	f.run()
	require.Equal(t, omsDomain.DispatchCheckByHand, f.store.get("r1").DispatchState)

	f.later(16 * time.Minute)
	f.run()
	r := f.store.get("r1")
	assert.Equal(t, omsDomain.CheckTooSoon, r.CheckOutcome, "no refund found does not count yet")
	_, err := f.d.TryAgain(staffCtx(), appoms.TryAgainInput{SalesOrderID: "order-1", RefundID: "r1"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundNotRetryable, "Try again is not available yet")

	f.later(16 * time.Minute)
	f.run()
	r = f.store.get("r1")
	require.Equal(t, omsDomain.CheckNoneFound, r.CheckOutcome, "the channel answers and has nothing: Try again")
	assert.Equal(t, 1, f.channel.calls, "a check never sends")

	f.channel.mode = channelPays
	_, err = f.d.TryAgain(staffCtx(), appoms.TryAgainInput{SalesOrderID: "order-1", RefundID: "r1"})
	require.NoError(t, err)
	_, err = f.d.TryAgain(staffCtx(), appoms.TryAgainInput{SalesOrderID: "order-1", RefundID: "r1"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundNotRetryable, "clicked twice: refused")
	f.run()

	r = f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.DispatchState)
	assert.Equal(t, 2, f.channel.calls)
	assert.NotEqual(t, f.channel.keys[0], f.channel.keys[1], "a new idempotency key for the new try")
	assert.Equal(t, int64(545), f.channel.moneyLeft(""))
	f.assertNeverTwice()
}

// Case 4: the channel handles the first request late, after the check.
func TestRefundDispatch_aRequestHandledLateIsNotPaidTwice(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.mode, f.channel.lateReads = channelPaysThenTimout, 2
	f.run()
	f.later(16 * time.Minute)
	f.run() // read 1: not visible yet, and too soon
	assert.Equal(t, omsDomain.CheckTooSoon, f.store.get("r1").CheckOutcome)
	f.later(16 * time.Minute)
	f.run() // read 2: still not visible: none found
	assert.Equal(t, omsDomain.CheckNoneFound, f.store.get("r1").CheckOutcome)

	_, err := f.d.TryAgain(staffCtx(), appoms.TryAgainInput{SalesOrderID: "order-1", RefundID: "r1"})
	require.NoError(t, err)
	f.channel.mode = channelPays
	f.run() // reads before sending: the late refund is there now

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.DispatchState)
	assert.Equal(t, 1, f.channel.calls, "read again just before sending: matched")
	f.assertNeverTwice()
}

// Case 4: the channel is down for days.
func TestRefundDispatch_anUnreachableChannelSendsNothingAndTheRefundWaits(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.readFails = 100

	for day := 0; day < 3; day++ {
		f.run()
		f.later(24 * time.Hour)
	}
	r := f.store.get("r1")
	assert.Zero(t, f.channel.calls, "if the read fails, nothing is sent")
	assert.Equal(t, omsDomain.DispatchPending, r.DispatchState, "still waiting, and shown")
	assert.Contains(t, r.LastError, "connection refused")

	f.channel.readFails = 0
	f.run()
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState, "completed afterwards")
	f.assertNeverTwice()
}

// A route that can't tell whether it still refunds the order (its lookup
// of where the order came from failed) sends nothing and fails nothing:
// the refund waits and is sent once the route can tell.
func TestRefundDispatch_aRouteThatCannotTellSendsNothingAndTheRefundWaits(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.canErr = errors.New("db down")

	f.run()

	r := f.store.get("r1")
	assert.Zero(t, f.channel.calls)
	assert.Equal(t, omsDomain.DispatchPending, r.DispatchState)
	assert.Contains(t, r.LastError, "db down")

	f.channel.canErr = nil
	f.later(time.Hour)
	f.run()
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	f.assertNeverTwice()
}

func TestRefundDispatch_aClearRefusalFailsWithoutRetries(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.mode = channelRefuses

	f.run()
	f.later(time.Hour)
	f.run()

	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchFailed, r.DispatchState)
	assert.Equal(t, "the gateway can't refund this payment", r.LastError)
	assert.Equal(t, 1, f.channel.calls, "no automatic retry")
	assert.Zero(t, f.outbox.count("oms.sales_order_refund.paid"), "no payment recorded")
	f.assertNeverTwice()
}

// The database fails when saving the result (a crash after the channel
// paid): the refund is held until its hold ends, then read first.
func TestRefundDispatch_aCrashAfterTheChannelPaidIsFoundNotSentAgain(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.store.okSaves, f.store.failSave = 1, 1 // the attempt is stored, the result is not
	f.run()
	assert.Equal(t, int64(545), f.channel.moneyLeft(""))
	assert.Equal(t, omsDomain.DispatchPending, f.store.get("r1").DispatchState, "still pending, held")

	f.later(5 * time.Minute)
	f.run()
	assert.Equal(t, 1, f.channel.calls, "held: nobody else takes it")

	f.later(6 * time.Minute) // the hold ended
	f.run()
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Equal(t, 1, f.channel.calls, "found in the channel, not sent again")
	f.assertNeverTwice()
}

func TestRefundDispatch_aRefundTheProviderHoldsAsPendingIsNotPaidYetNorSentAgain(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.mode = channelHoldsPending

	f.run()
	r := f.store.get("r1")
	assert.Equal(t, omsDomain.DispatchPending, r.DispatchState)
	assert.Equal(t, "re_1", r.ChannelRefundReference)
	require.NotNil(t, r.NotBefore)

	f.later(20 * time.Minute)
	f.run()
	assert.Equal(t, 1, f.channel.calls, "not sent again")
	assert.Equal(t, omsDomain.DispatchPending, f.store.get("r1").DispatchState)

	f.channel.mu.Lock()
	f.channel.refunds[0].Status = omsDomain.ChannelRefundPaid
	f.channel.mu.Unlock()
	f.later(20 * time.Minute)
	f.run()
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	f.assertNeverTwice()
}

// Case 4: two refunds of the same amount on one order, one of them paid.
func TestRefundDispatch_ofTwoRefundsOfTheSameAmountOnlyTheUnpaidIsSent(t *testing.T) {
	paid := dispatchRefund("r0", 545, dispatchStart.Add(-time.Hour))
	paid.State, paid.DispatchState, paid.ChannelRefundReference = omsDomain.RefundStatePaid, omsDomain.DispatchPaidAutomatically, "re_1"
	f := newDispatchFixture(t, paid, dispatchRefund("r1", 545, dispatchStart))
	f.channel.refunds = []omsDomain.ChannelRefund{{Reference: "re_1", OurRefundID: "r0", AmountMinorUnits: 545, CurrencyCode: "EUR", Status: omsDomain.ChannelRefundPaid}}

	f.run()

	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Equal(t, int64(545), f.channel.moneyLeft("r1"))
	assert.Equal(t, int64(1090), f.channel.moneyLeft(""))
	f.assertNeverTwice()
}

// Two refunds that together exceed what is left: only what fits is paid.
func TestRefundDispatch_twoRefundsThatDoNotBothFit(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 2000, dispatchStart), dispatchRefund("r2", 2000, dispatchStart.Add(time.Second)))
	f.run()
	f.run()
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Equal(t, omsDomain.DispatchFailed, f.store.get("r2").DispatchState)
	assert.Equal(t, int64(2000), f.channel.moneyLeft(""))
	f.assertNeverTwice()
}

func TestRefundDispatch_aRouteThatCanNoLongerRefundTheOrderFails(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.can = false // reconnected to a different shop
	f.run()
	assert.Equal(t, omsDomain.DispatchFailed, f.store.get("r1").DispatchState)
	assert.Zero(t, f.channel.calls)
}

// Case 4: staff refunded it in the channel meanwhile -- matched by hand,
// nothing sent; matching one linked already is refused.
func TestRefundDispatch_aRefundMadeInTheChannelIsCheckedByHandThenMatched(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart), dispatchRefund("r2", 545, dispatchStart.Add(time.Second)))
	f.channel.adminRefund("re_admin", 545)

	f.run()
	r := f.store.get("r1")
	require.Equal(t, omsDomain.DispatchCheckByHand, r.DispatchState)
	assert.Equal(t, omsDomain.CheckCandidate, r.CheckOutcome)
	assert.Zero(t, f.channel.calls, "nothing sent before staff choose")

	check, err := f.d.CheckAgain(staffCtx(), "order-1", "r1")
	require.NoError(t, err)
	require.Len(t, check.Candidates, 1)
	assert.Equal(t, "re_admin", check.Candidates[0].Reference)

	_, err = f.d.Match(staffCtx(), appoms.MatchInput{SalesOrderID: "order-1", RefundID: "r1", Reference: "nope"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundMatchNotFound)

	matched, err := f.d.Match(staffCtx(), appoms.MatchInput{SalesOrderID: "order-1", RefundID: "r1", Reference: "re_admin"})
	require.NoError(t, err)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, matched.DispatchState)
	assert.Equal(t, "re_admin", matched.ChannelRefundReference)
	assert.Equal(t, 1, f.outbox.count("oms.sales_order_refund.paid"))

	_, err = f.d.Match(staffCtx(), appoms.MatchInput{SalesOrderID: "order-1", RefundID: "r2", Reference: "re_admin"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundReferenceLinked, "one channel refund, one refund")

	assert.Equal(t, omsDomain.CheckCandidate, f.store.get("r2").CheckOutcome, "it could have been r2's too")
	check, err = f.d.CheckAgain(staffCtx(), "order-1", "r2")
	require.NoError(t, err)
	assert.Equal(t, omsDomain.CheckNoneFound, check.Refund.CheckOutcome, "the admin refund is r1's now")
	_, err = f.d.TryAgain(staffCtx(), appoms.TryAgainInput{SalesOrderID: "order-1", RefundID: "r2"})
	require.NoError(t, err)
	f.run()
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r2").DispatchState)
	assert.Equal(t, 1, f.channel.calls)
	f.assertNeverTwice()
}

func TestRefundDispatch_staffConfirmingAChannelRefundIsDifferentLetsTryAgainSend(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))
	f.channel.adminRefund("re_admin", 545)
	f.run()

	_, err := f.d.TryAgain(staffCtx(), appoms.TryAgainInput{SalesOrderID: "order-1", RefundID: "r1"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundNotRetryable, "nothing is sent before staff choose")
	_, err = f.d.TryAgain(staffCtx(), appoms.TryAgainInput{SalesOrderID: "order-1", RefundID: "r1", ConfirmDifferent: []string{"re_admin"}})
	require.NoError(t, err)
	f.run()

	assert.Equal(t, omsDomain.DispatchPaidAutomatically, f.store.get("r1").DispatchState)
	assert.Equal(t, int64(545+545), f.channel.moneyLeft(""))
	f.assertNeverTwice()
}

func TestRefundDispatch_matchingAnotherAmountNeedsConfirmation(t *testing.T) {
	r := dispatchRefund("r1", 545, dispatchStart)
	r.DispatchState, r.CheckOutcome = omsDomain.DispatchCheckByHand, omsDomain.CheckCandidate
	f := newDispatchFixture(t, r)
	f.channel.adminRefund("re_admin", 500)

	_, err := f.d.Match(staffCtx(), appoms.MatchInput{SalesOrderID: "order-1", RefundID: "r1", Reference: "re_admin"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundMatchAmountDiffers)
	assert.Contains(t, err.Error(), "5.00 EUR")

	got, err := f.d.Match(staffCtx(), appoms.MatchInput{SalesOrderID: "order-1", RefundID: "r1", Reference: "re_admin", AcceptAmountDifference: true})
	require.NoError(t, err)
	require.NotNil(t, got.ChannelAmountMinorUnits)
	assert.Equal(t, int64(500), *got.ChannelAmountMinorUnits, "both amounts kept")
}

func TestRefundDispatch_matchingARefundTheChannelOnlyRecordedIsRefused(t *testing.T) {
	r := dispatchRefund("r1", 545, dispatchStart)
	r.DispatchState = omsDomain.DispatchCheckByHand
	f := newDispatchFixture(t, r)
	f.channel.refunds = []omsDomain.ChannelRefund{{Reference: "wc_manual", AmountMinorUnits: 545, CurrencyCode: "EUR", Status: omsDomain.ChannelRefundRecordedOnly}}

	_, err := f.d.Match(staffCtx(), appoms.MatchInput{SalesOrderID: "order-1", RefundID: "r1", Reference: "wc_manual"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundMatchNotPaid)
}

func TestRefundDispatch_aDismissedRefundIsNeverSentByAJobQueuedEarlier(t *testing.T) {
	f := newDispatchFixture(t, dispatchRefund("r1", 545, dispatchStart))

	got, err := f.d.Dismiss(staffCtx(), appoms.RefundNoteInput{SalesOrderID: "order-1", RefundID: "r1", Note: "customer took another product"})
	require.NoError(t, err)
	assert.Equal(t, omsDomain.DispatchNotNeeded, got.DispatchState)
	assert.Equal(t, omsDomain.RefundStateDismissed, got.State)
	f.run()
	assert.Zero(t, f.channel.calls)

	_, err = f.d.TryAgain(staffCtx(), appoms.TryAgainInput{SalesOrderID: "order-1", RefundID: "r1"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundNotRetryable, "refused by the API, not only hidden")
	_, err = f.d.Dismiss(staffCtx(), appoms.RefundNoteInput{SalesOrderID: "order-1", RefundID: "r1", Note: "again"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundNotDismissable)
	_, err = f.d.Dismiss(staffCtx(), appoms.RefundNoteInput{SalesOrderID: "order-1", RefundID: "r1", Note: " "})
	assert.ErrorIs(t, err, omsDomain.ErrRefundNoteRequired)
}

func TestRefundDispatch_actionsOnARefundBeingSentAreRefused(t *testing.T) {
	r := dispatchRefund("r1", 545, dispatchStart)
	until := dispatchStart.Add(5 * time.Minute)
	r.ClaimToken, r.ClaimedUntil = "w1", &until
	f := newDispatchFixture(t, r)

	_, err := f.d.Dismiss(staffCtx(), appoms.RefundNoteInput{SalesOrderID: "order-1", RefundID: "r1", Note: "no"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundBeingSent)
	_, err = f.d.Match(staffCtx(), appoms.MatchInput{SalesOrderID: "order-1", RefundID: "r1", Reference: "re_1"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundBeingSent)
	_, err = f.d.CheckAgain(staffCtx(), "order-1", "r1")
	assert.ErrorIs(t, err, omsDomain.ErrRefundBeingSent)
	assert.True(t, omsDomain.IsRefundDispatchRefusal(err))
}

func TestRefundDispatch_undoMarkPaid(t *testing.T) {
	r := dispatchRefund("r1", 545, dispatchStart)
	r.MarkPaid(omsDomain.RefundPayment{PaidOn: dispatchStart, Reference: "bank"})
	withPayment := dispatchRefund("r2", 100, dispatchStart)
	withPayment.MarkPaid(omsDomain.RefundPayment{PaidOn: dispatchStart})
	payment := "pay-1"
	withPayment.InvoicePaymentID = &payment
	auto := dispatchRefund("r3", 100, dispatchStart)
	auto.State, auto.DispatchState = omsDomain.RefundStatePaid, omsDomain.DispatchPaidAutomatically
	f := newDispatchFixture(t, r, withPayment, auto)

	_, err := f.d.UndoPaid(staffCtx(), appoms.RefundNoteInput{SalesOrderID: "order-1", RefundID: "r1"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundNoteRequired, "a reason is required")

	got, err := f.d.UndoPaid(staffCtx(), appoms.RefundNoteInput{SalesOrderID: "order-1", RefundID: "r1", Note: "clicked by mistake"})
	require.NoError(t, err)
	assert.Equal(t, omsDomain.DispatchCheckByHand, got.DispatchState)
	assert.Equal(t, omsDomain.RefundStateOpen, got.State)
	assert.Nil(t, got.PaidOn)
	assert.Equal(t, "clicked by mistake", got.DispatchNote)
	assert.True(t, f.orders.orders["order-1"].NeedsManualRefundReview)
	assert.Equal(t, 1, f.outbox.count("oms.sales_order_refund.payment_reverted"))

	_, err = f.d.UndoPaid(staffCtx(), appoms.RefundNoteInput{SalesOrderID: "order-1", RefundID: "r2", Note: "x"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundUndoPaymentLinked, "remove the payment on the invoice first")
	_, err = f.d.UndoPaid(staffCtx(), appoms.RefundNoteInput{SalesOrderID: "order-1", RefundID: "r3", Note: "x"})
	assert.ErrorIs(t, err, omsDomain.ErrRefundNotUndoable)
}

func TestRefundDispatch_checkAgainOnAnOldRefundFindsItsRouteAndNeverSends(t *testing.T) {
	old := dispatchRefund("r1", 545, dispatchStart)
	old.Route, old.DispatchState, old.CheckOutcome = "", omsDomain.DispatchCheckByHand, omsDomain.CheckNeverSent
	f := newDispatchFixture(t, old)

	f.run()
	assert.Zero(t, f.channel.calls, "old refunds are never sent by themselves")

	check, err := f.d.CheckAgain(staffCtx(), "order-1", "r1")
	require.NoError(t, err)
	assert.Equal(t, "stripe", check.Refund.Route)
	assert.Equal(t, omsDomain.CheckNoneFound, check.Refund.CheckOutcome)
	assert.Zero(t, f.channel.calls)
}

func TestRefundDispatch_checkAgainWhenTheChannelIsDownStaysCheckByHand(t *testing.T) {
	r := dispatchRefund("r1", 545, dispatchStart)
	r.DispatchState, r.CheckOutcome = omsDomain.DispatchCheckByHand, omsDomain.CheckUnclear
	f := newDispatchFixture(t, r)
	f.channel.readFails = 1

	check, err := f.d.CheckAgain(staffCtx(), "order-1", "r1")
	require.NoError(t, err)
	assert.Equal(t, omsDomain.CheckUnreachable, check.Refund.CheckOutcome)
	assert.False(t, check.Refund.CanTryAgain(), "Try again is not available")
}
