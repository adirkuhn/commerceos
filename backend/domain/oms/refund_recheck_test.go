package oms_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

var recheckPaidAt = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

func paidAutomatically() omsDomain.SalesOrderRefund {
	paidOn := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	amount := int64(545)
	return omsDomain.SalesOrderRefund{ID: "r1", Route: "woocommerce", State: omsDomain.RefundStatePaid, PaidOn: &paidOn,
		DispatchState: omsDomain.DispatchPaidAutomatically, AmountMinorUnits: 545, CurrencyCode: "EUR",
		Reference: "conn-1:901", ChannelRefundReference: "conn-1:901", ChannelAmountMinorUnits: &amount}
}

func TestWooRefundMethod_recheckAfterIsItsHours(t *testing.T) {
	assert.Equal(t, 48*time.Hour, omsDomain.WooRefundMethod{RecheckAfterHours: 48}.RecheckAfter())
	assert.Zero(t, omsDomain.WooRefundMethod{}.RecheckAfter(), "0 is off")
}

func TestScheduleRecheck_dueThatLongAfterItWasPaid(t *testing.T) {
	r := paidAutomatically()
	was := recheckPaidAt.Add(-time.Hour)
	r.RecheckedAt = &was

	r.ScheduleRecheck(recheckPaidAt, 48*time.Hour)

	require.NotNil(t, r.RecheckDueAt)
	assert.Equal(t, recheckPaidAt.Add(48*time.Hour), *r.RecheckDueAt)
	assert.Nil(t, r.RecheckedAt, "a new payment is checked anew")
	assert.True(t, r.RecheckPending())
}

func TestScheduleRecheck_offWhenZero(t *testing.T) {
	r := paidAutomatically()
	due := recheckPaidAt
	r.RecheckDueAt = &due

	r.ScheduleRecheck(recheckPaidAt, 0)

	assert.Nil(t, r.RecheckDueAt)
	assert.False(t, r.RecheckPending())
}

func TestRecheckPending_onlyForARefundStillPaidAutomaticallyAndNotCheckedYet(t *testing.T) {
	r := paidAutomatically()
	r.ScheduleRecheck(recheckPaidAt, time.Hour)
	assert.True(t, r.RecheckPending())

	checked := r
	checked.MarkRechecked(recheckPaidAt.Add(time.Hour))
	assert.False(t, checked.RecheckPending(), "checked once")

	byHand := r
	byHand.State, byHand.DispatchState = omsDomain.RefundStatePaid, omsDomain.DispatchPaidByHand
	assert.False(t, byHand.RecheckPending(), "staff paid it: nothing to read")
}

func TestDecideRecheck_ourRefundStillThereIsConfirmed(t *testing.T) {
	r := paidAutomatically()
	byRef := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{{Reference: "conn-1:901", AmountMinorUnits: 545, Status: omsDomain.ChannelRefundPaid}}}
	byOurID := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{{Reference: "conn-1:777", OurRefundID: "r1", AmountMinorUnits: 545, Status: omsDomain.ChannelRefundPaid}}}

	assert.Equal(t, omsDomain.RecheckConfirmed, omsDomain.DecideRecheck(r, byRef))
	assert.Equal(t, omsDomain.RecheckConfirmed, omsDomain.DecideRecheck(r, byOurID), "carrying our id")
}

func TestDecideRecheck_goneOrFailedDisappeared(t *testing.T) {
	r := paidAutomatically()
	other := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{{Reference: "conn-1:902", OurRefundID: "r2", AmountMinorUnits: 545, Status: omsDomain.ChannelRefundPaid}}}
	failed := omsDomain.ChannelRefunds{Refunds: []omsDomain.ChannelRefund{{Reference: "conn-1:901", OurRefundID: "r1", Status: omsDomain.ChannelRefundFailed}}}

	assert.Equal(t, omsDomain.RecheckDisappeared, omsDomain.DecideRecheck(r, omsDomain.ChannelRefunds{}))
	assert.Equal(t, omsDomain.RecheckDisappeared, omsDomain.DecideRecheck(r, other), "another refund is not this one")
	assert.Equal(t, omsDomain.RecheckDisappeared, omsDomain.DecideRecheck(r, failed), "failed at the provider: no money moved")
}

func TestMarkDisappeared_openAgainToCheckByHandWithoutTheGoneReference(t *testing.T) {
	r := paidAutomatically()
	r.ScheduleRecheck(recheckPaidAt, 48*time.Hour)
	now := recheckPaidAt.Add(48 * time.Hour)

	r.MarkDisappeared(now)

	assert.Equal(t, omsDomain.RefundStateOpen, r.State, "the customer is owed it again")
	assert.Nil(t, r.PaidOn)
	assert.Equal(t, omsDomain.DispatchCheckByHand, r.Dispatch())
	assert.Equal(t, omsDomain.CheckDisappeared, r.CheckOutcome)
	assert.Empty(t, r.ChannelRefundReference, "the channel's refund is gone: nothing links it")
	assert.Nil(t, r.ChannelAmountMinorUnits)
	assert.Empty(t, r.Reference, "the reference was the gone refund's")
	assert.Contains(t, r.LastError, "conn-1:901", "the gone refund is named")
	require.NotNil(t, r.RecheckedAt)
	assert.Equal(t, now, *r.RecheckedAt)
	assert.Equal(t, now, *r.LastCheckedAt)
	assert.False(t, r.RecheckPending())
}

func TestMarkDisappeared_keepsAReferenceStaffGave(t *testing.T) {
	r := paidAutomatically()
	r.Reference = "bank-42"

	r.MarkDisappeared(recheckPaidAt)

	assert.Equal(t, "bank-42", r.Reference)
}

func TestDisappeared_staffMaySendItAgainOrTryAgain(t *testing.T) {
	r := paidAutomatically()
	r.MarkDisappeared(recheckPaidAt)

	assert.NoError(t, r.StaffSendable(recheckPaidAt), "the channel confirmed it is gone; the job reads it again before sending")
	assert.True(t, r.CanTryAgain())
}

func TestDeferRecheck_movesTheDueTimeAndSaysWhy(t *testing.T) {
	r := paidAutomatically()
	r.ScheduleRecheck(recheckPaidAt, time.Hour)
	later := recheckPaidAt.Add(3 * time.Hour)

	r.DeferRecheck(later, "could not read the shop")

	assert.Equal(t, later, *r.RecheckDueAt)
	assert.Equal(t, "could not read the shop", r.LastError)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch(), "never flipped on an unclear read")
	assert.True(t, r.RecheckPending())
}

func TestMarkRechecked_staysPaid(t *testing.T) {
	r := paidAutomatically()
	r.ScheduleRecheck(recheckPaidAt, time.Hour)
	r.DeferRecheck(recheckPaidAt.Add(2*time.Hour), "could not read")
	now := recheckPaidAt.Add(2 * time.Hour)

	r.MarkRechecked(now)

	assert.Equal(t, now, *r.RecheckedAt)
	assert.Empty(t, r.LastError)
	assert.Equal(t, omsDomain.DispatchPaidAutomatically, r.Dispatch())
	assert.Equal(t, "conn-1:901", r.ChannelRefundReference)
}
