package oms_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// The made-up order of #295: €32.70 paid online.
var dispatchNow = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func paidOrder() omsDomain.SalesOrder {
	return omsDomain.SalesOrder{ID: "order-1", Status: omsDomain.SalesOrderStatusProcessing, TotalMinorUnits: 3270, CurrencyCode: "EUR"}
}

func pendingRefund(id string, amount int64, createdAt time.Time) omsDomain.SalesOrderRefund {
	return omsDomain.SalesOrderRefund{ID: id, SalesOrderID: "order-1", AmountMinorUnits: amount, CurrencyCode: "EUR",
		State: omsDomain.RefundStateOpen, DispatchState: omsDomain.DispatchPending, Route: "stripe", CreatedAt: createdAt}
}

func paidChannelRefund(ref, ours string, amount int64) omsDomain.ChannelRefund {
	return omsDomain.ChannelRefund{Reference: ref, OurRefundID: ours, AmountMinorUnits: amount, CurrencyCode: "EUR", Status: omsDomain.ChannelRefundPaid}
}

func decide(mode omsDomain.DispatchMode, r omsDomain.SalesOrderRefund, others omsDomain.SalesOrderRefunds, channel omsDomain.ChannelRefunds) omsDomain.DispatchDecision {
	return omsDomain.DecideDispatch(omsDomain.DispatchInput{Mode: mode, Order: paidOrder(), Refund: r, Others: append(others, r), Channel: channel, Now: dispatchNow})
}

func TestDecideDispatch_happyFlowSendsWhenTheChannelHasNothing(t *testing.T) {
	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), nil, omsDomain.ChannelRefunds{})
	assert.Equal(t, omsDomain.DecideSend, d.Kind)
	assert.Equal(t, int64(3270), d.Remaining)
}

func TestDecideDispatch_neverMoreThanWasPaid(t *testing.T) {
	earlier := dispatchNow.Add(-time.Hour)
	paid := pendingRefund("r0", 3000, earlier)
	paid.State, paid.DispatchState, paid.ChannelRefundReference = omsDomain.RefundStatePaid, omsDomain.DispatchPaidAutomatically, "re_0"
	channel := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("re_0", "r0", 3000)}}

	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), omsDomain.SalesOrderRefunds{paid}, channel)

	assert.Equal(t, omsDomain.DecideFail, d.Kind)
	assert.Equal(t, int64(270), d.Remaining, "the paid refund is counted once, not as ours and as the channel's")
	assert.Contains(t, d.Reason, "2.70 EUR")
}

func TestDecideDispatch_aRefundMadeInTheChannelsAdminLowersWhatIsLeft(t *testing.T) {
	channel := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("wc_9", "", 3000)}}
	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), nil, channel)
	assert.Equal(t, omsDomain.DecideFail, d.Kind)
	assert.Equal(t, int64(270), d.Remaining)
}

func TestDecideDispatch_pendingAndUnclearRefundsCountAsUsed(t *testing.T) {
	older := dispatchNow.Add(-time.Hour)
	unclear := pendingRefund("r0", 2000, dispatchNow.Add(time.Hour)) // newer, but sent: counts
	unclear.DispatchState, unclear.Attempts = omsDomain.DispatchCheckByHand, 1
	waiting := pendingRefund("r00", 1000, older)

	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), omsDomain.SalesOrderRefunds{unclear, waiting}, omsDomain.ChannelRefunds{})

	assert.Equal(t, omsDomain.DecideFail, d.Kind)
	assert.Equal(t, int64(270), d.Remaining)
}

func TestDecideDispatch_ofTwoThatDoNotBothFitTheOlderIsPaid(t *testing.T) {
	older := pendingRefund("a", 2000, dispatchNow.Add(-time.Minute))
	newer := pendingRefund("b", 2000, dispatchNow)

	assert.Equal(t, omsDomain.DecideSend, decide(omsDomain.ModeSend, older, omsDomain.SalesOrderRefunds{newer}, omsDomain.ChannelRefunds{}).Kind)
	assert.Equal(t, omsDomain.DecideFail, decide(omsDomain.ModeSend, newer, omsDomain.SalesOrderRefunds{older}, omsDomain.ChannelRefunds{}).Kind)
}

func TestDecideDispatch_theChannelSayingLessWasPaidWins(t *testing.T) {
	paid := int64(500)
	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), nil, omsDomain.ChannelRefunds{PaidMinorUnits: &paid})
	assert.Equal(t, omsDomain.DecideFail, d.Kind)
	assert.Equal(t, int64(500), d.Remaining)
}

func TestDecideDispatch_aDismissedRefundIsNotCounted(t *testing.T) {
	dismissed := pendingRefund("r0", 3000, dispatchNow.Add(-time.Hour))
	dismissed.State, dismissed.DispatchState = omsDomain.RefundStateDismissed, omsDomain.DispatchNotNeeded
	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), omsDomain.SalesOrderRefunds{dismissed}, omsDomain.ChannelRefunds{})
	assert.Equal(t, omsDomain.DecideSend, d.Kind)
}

func TestDecideDispatch_refusedBeforeTheChannelIsCalled(t *testing.T) {
	zero := pendingRefund("r1", 0, dispatchNow)
	assert.Equal(t, omsDomain.DecideFail, decide(omsDomain.ModeSend, zero, nil, omsDomain.ChannelRefunds{}).Kind)
	negative := pendingRefund("r1", -5, dispatchNow)
	assert.Equal(t, omsDomain.DecideFail, decide(omsDomain.ModeSend, negative, nil, omsDomain.ChannelRefunds{}).Kind)
	dollars := pendingRefund("r1", 545, dispatchNow)
	dollars.CurrencyCode = "USD"
	assert.Equal(t, omsDomain.DecideFail, decide(omsDomain.ModeSend, dollars, nil, omsDomain.ChannelRefunds{}).Kind)
	euros := pendingRefund("r1", 545, dispatchNow)
	assert.Equal(t, omsDomain.DecideFail, decide(omsDomain.ModeSend, euros, nil, omsDomain.ChannelRefunds{CurrencyCode: "GBP"}).Kind,
		"the channel took the payment in another currency")
}

func TestDecideDispatch_unpaidCancelledOrRefundedOrdersAreNeverSent(t *testing.T) {
	for _, status := range []omsDomain.SalesOrderStatus{omsDomain.SalesOrderStatusPending, omsDomain.SalesOrderStatusCancelled, omsDomain.SalesOrderStatusRefunded, omsDomain.SalesOrderStatusFailed} {
		order := paidOrder()
		order.Status = status
		d := omsDomain.DecideDispatch(omsDomain.DispatchInput{Mode: omsDomain.ModeSend, Order: order, Refund: pendingRefund("r1", 545, dispatchNow), Now: dispatchNow})
		assert.Equal(t, omsDomain.DecideFail, d.Kind, status)
	}
}

// Case 4 of #295: the connection was lost after the channel paid.
func TestDecideDispatch_aRefundWithOurReferenceIsMatchedNotSent(t *testing.T) {
	r := pendingRefund("r1", 545, dispatchNow)
	r.Attempts, r.LastAttemptAt = 1, ptrTime(dispatchNow.Add(-time.Minute))
	for _, mode := range []omsDomain.DispatchMode{omsDomain.ModeSend, omsDomain.ModeCheck} {
		d := decide(mode, r, nil, omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("re_1", "r1", 545)}})
		require.Equal(t, omsDomain.DecideMatched, d.Kind)
		assert.Equal(t, "re_1", d.Channel.Reference)
	}
}

func TestDecideDispatch_theStoredReferenceAlsoMatches(t *testing.T) {
	r := pendingRefund("r1", 545, dispatchNow)
	r.ChannelRefundReference = "re_1"
	d := decide(omsDomain.ModeSend, r, nil, omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("re_1", "", 545)}})
	assert.Equal(t, omsDomain.DecideMatched, d.Kind)
}

func TestDecideDispatch_theChannelConfirmingAnotherAmountIsCheckedByHand(t *testing.T) {
	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), nil, omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("re_1", "r1", 500)}})
	assert.Equal(t, omsDomain.DecideCheckByHand, d.Kind)
	assert.Equal(t, omsDomain.CheckAmountDiffers, d.Outcome)
	assert.Contains(t, d.Reason, "5.00 EUR")
	assert.Contains(t, d.Reason, "5.45 EUR")
}

func TestDecideDispatch_twoChannelRefundsForOneOfOursIsCheckedByHand(t *testing.T) {
	channel := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("re_1", "r1", 545), paidChannelRefund("re_2", "r1", 545)}}
	assert.Equal(t, omsDomain.DecideCheckByHand, decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), nil, channel).Kind)
}

func TestDecideDispatch_theProviderHoldingOurRefundAsPendingWaits(t *testing.T) {
	c := paidChannelRefund("re_1", "r1", 545)
	c.Status = omsDomain.ChannelRefundPending
	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), nil, omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{c}})
	assert.Equal(t, omsDomain.DecideWait, d.Kind, "not paid yet, and not sent again")
	require.NotNil(t, d.Until)
}

func TestDecideDispatch_aRefundTheChannelRecordedWithoutPayingIsNeverPaidAutomatically(t *testing.T) {
	c := paidChannelRefund("wc_1", "r1", 545)
	c.Status = omsDomain.ChannelRefundRecordedOnly
	d := decide(omsDomain.ModeCheck, pendingRefund("r1", 545, dispatchNow), nil, omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{c}})
	assert.Equal(t, omsDomain.DecideCheckByHand, d.Kind)
	assert.Equal(t, omsDomain.CheckNotPaid, d.Outcome)
}

func TestDecideDispatch_ourRefundThatFailedInTheChannelFails(t *testing.T) {
	r := pendingRefund("r1", 545, dispatchNow)
	r.ChannelRefundReference = "re_1"
	c := paidChannelRefund("re_1", "r1", 545)
	c.Status = omsDomain.ChannelRefundFailed
	d := decide(omsDomain.ModeSend, r, nil, omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{c}})
	assert.Equal(t, omsDomain.DecideFail, d.Kind, "accepted, then failed: back to the list, not sent again by itself")

	r.ChannelRefundReference = "" // staff chose Try again: the older try is left behind
	d = decide(omsDomain.ModeSend, r, nil, omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{c}})
	assert.Equal(t, omsDomain.DecideSend, d.Kind, "a failed refund moved no money")
}

// Case 4: staff refunded it in the channel's admin meanwhile.
func TestDecideDispatch_anUnlinkedChannelRefundOfTheSameAmountIsCheckedByHand(t *testing.T) {
	channel := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("wc_7", "", 545)}}
	for _, mode := range []omsDomain.DispatchMode{omsDomain.ModeSend, omsDomain.ModeCheck} {
		d := decide(mode, pendingRefund("r1", 545, dispatchNow), nil, channel)
		require.Equal(t, omsDomain.DecideCheckByHand, d.Kind)
		assert.Equal(t, omsDomain.CheckCandidate, d.Outcome)
		require.Len(t, d.Candidates, 1)
		assert.Equal(t, "wc_7", d.Candidates[0].Reference)
	}
}

func TestDecideDispatch_aChannelRefundStaffConfirmedIsDifferentOnlyLowersWhatIsLeft(t *testing.T) {
	r := pendingRefund("r1", 545, dispatchNow)
	r.IgnoredChannelRefunds = []string{"wc_7"}
	d := decide(omsDomain.ModeSend, r, nil, omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("wc_7", "", 545)}})
	assert.Equal(t, omsDomain.DecideSend, d.Kind)
	assert.Equal(t, int64(3270-545), d.Remaining)
}

func TestDecideDispatch_ourRefundOfARefundThisDatabaseDoesNotHaveIsACandidate(t *testing.T) {
	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), nil,
		omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("re_9", "lost-in-a-restore", 100)}})
	assert.Equal(t, omsDomain.CheckCandidate, d.Outcome)
}

// Case 4: two refunds of the same amount on one order, one of them paid.
func TestDecideDispatch_ofTwoRefundsOfTheSameAmountOnlyTheUnpaidIsSent(t *testing.T) {
	paid := pendingRefund("r0", 545, dispatchNow.Add(-time.Hour))
	paid.State, paid.DispatchState, paid.ChannelRefundReference = omsDomain.RefundStatePaid, omsDomain.DispatchPaidAutomatically, "re_0"
	channel := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("re_0", "r0", 545)}}

	d := decide(omsDomain.ModeSend, pendingRefund("r1", 545, dispatchNow), omsDomain.SalesOrderRefunds{paid}, channel)

	assert.Equal(t, omsDomain.DecideSend, d.Kind, "the channel's refund is the other one's, not a candidate")
	assert.Equal(t, int64(3270-545), d.Remaining)
}

// Case 4: "no refund found" counts only after a waiting time since the
// last attempt (the channel may handle the first request late).
func TestDecideDispatch_noRefundFoundOnlyCountsAfterTheWait(t *testing.T) {
	r := pendingRefund("r1", 545, dispatchNow)
	r.Attempts, r.LastAttemptAt = 1, ptrTime(dispatchNow.Add(-time.Minute))

	send := decide(omsDomain.ModeSend, r, nil, omsDomain.ChannelRefunds{})
	assert.Equal(t, omsDomain.DecideWait, send.Kind, "a crash after the call: not sent again yet")
	require.NotNil(t, send.Until)
	assert.Equal(t, r.LastAttemptAt.Add(omsDomain.RefundRecheckWait), *send.Until)

	check := decide(omsDomain.ModeCheck, r, nil, omsDomain.ChannelRefunds{})
	assert.Equal(t, omsDomain.DecideCheckByHand, check.Kind)
	assert.Equal(t, omsDomain.CheckTooSoon, check.Outcome, "Try again is not offered yet")

	r.LastAttemptAt = ptrTime(dispatchNow.Add(-omsDomain.RefundRecheckWait - time.Second))
	assert.Equal(t, omsDomain.DecideSend, decide(omsDomain.ModeSend, r, nil, omsDomain.ChannelRefunds{}).Kind, "crash before the call: sent once after the wait")
	assert.Equal(t, omsDomain.DecideNoneFound, decide(omsDomain.ModeCheck, r, nil, omsDomain.ChannelRefunds{}).Kind, "Try again becomes available")
}

func TestDecideDispatch_aCheckNeverSends(t *testing.T) {
	d := decide(omsDomain.ModeCheck, pendingRefund("r1", 545, dispatchNow), nil, omsDomain.ChannelRefunds{})
	assert.Equal(t, omsDomain.DecideNoneFound, d.Kind)
}

func TestRefundRemaining_aLinkedChannelRefundCountsAtTheHigherOfTheTwoAmounts(t *testing.T) {
	paid := pendingRefund("r0", 500, dispatchNow.Add(-time.Hour))
	paid.State, paid.DispatchState, paid.ChannelRefundReference = omsDomain.RefundStatePaid, omsDomain.DispatchPaidAutomatically, "re_0"
	in := omsDomain.DispatchInput{Order: paidOrder(), Refund: pendingRefund("r1", 545, dispatchNow), Others: omsDomain.SalesOrderRefunds{paid},
		Channel: omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{paidChannelRefund("re_0", "r0", 600)}}, Now: dispatchNow}
	assert.Equal(t, int64(3270-600), omsDomain.RefundRemaining(in))
}

func TestRefundRemaining_failedChannelRefundsMoveNoMoney(t *testing.T) {
	c := paidChannelRefund("re_0", "", 3000)
	c.Status = omsDomain.ChannelRefundFailed
	in := omsDomain.DispatchInput{Order: paidOrder(), Refund: pendingRefund("r1", 545, dispatchNow),
		Channel: omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{c}}, Now: dispatchNow}
	assert.Equal(t, int64(3270), omsDomain.RefundRemaining(in))
}

func TestFormatMinorUnits(t *testing.T) {
	assert.Equal(t, "0.01 EUR", omsDomain.FormatMinorUnits(1, "eur"))
	assert.Equal(t, "0.10 EUR", omsDomain.FormatMinorUnits(10, "EUR"))
	assert.Equal(t, "2.05 EUR", omsDomain.FormatMinorUnits(205, "EUR"))
	assert.Equal(t, "1000.00 EUR", omsDomain.FormatMinorUnits(100000, "EUR"))
	assert.Equal(t, "-5.45 EUR", omsDomain.FormatMinorUnits(-545, "EUR"))
}

func ptrTime(t time.Time) *time.Time { return &t }

func TestDecideConfirmed(t *testing.T) {
	r := pendingRefund("r1", 545, dispatchNow)
	paid := omsDomain.DecideConfirmed(r, paidChannelRefund("re_1", "", 545), dispatchNow)
	require.Equal(t, omsDomain.DecideMatched, paid.Kind)
	assert.Equal(t, "re_1", paid.Channel.Reference)

	pending := paidChannelRefund("re_1", "r1", 545)
	pending.Status = omsDomain.ChannelRefundPending
	assert.Equal(t, omsDomain.DecideWait, omsDomain.DecideConfirmed(r, pending, dispatchNow).Kind)

	failed := paidChannelRefund("re_1", "r1", 545)
	failed.Status = omsDomain.ChannelRefundFailed
	assert.Equal(t, omsDomain.DecideFail, omsDomain.DecideConfirmed(r, failed, dispatchNow).Kind)

	other := omsDomain.DecideConfirmed(r, paidChannelRefund("re_1", "r1", 500), dispatchNow)
	assert.Equal(t, omsDomain.CheckAmountDiffers, other.Outcome, "another amount than was asked: both shown")

	noRef := omsDomain.DecideConfirmed(r, paidChannelRefund("", "r1", 545), dispatchNow)
	assert.Equal(t, omsDomain.DecideCheckByHand, noRef.Kind)
}
