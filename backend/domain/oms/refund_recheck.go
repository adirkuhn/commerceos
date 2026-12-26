package oms

import (
	"context"
	"time"
)

// Reading a refund paid automatically again, some time later (#295,
// part 3). A payment provider may refuse a refund after its channel said
// it was paid: the Revolut plugin for WooCommerce then deletes the
// WooCommerce refund, up to about two days later. A route that can be read
// again for it (RefundRecheckPolicy: WooCommerce, per payment method) gets
// a due time when the refund is recorded paid; the refund_dispatch job
// reads the route once at that time. Our refund still there: it stays
// paid (rechecked). Gone, or failed there: the customer is owed it again,
// to check by hand (CheckDisappeared). A read that fails moves the due
// time on; it never changes the refund.

// CheckDisappeared: the refund was paid automatically, but its route has
// it no more (or holds it as failed) when read again: the payment provider
// may have refused it. Staff check there, then pay by hand or send again.
const CheckDisappeared CheckOutcome = "disappeared"

// RefundRecheckPolicy is a route whose refunds paid automatically are read
// again RecheckAfter later (0: never). Asked when the refund is recorded
// paid, so changing the setting afterwards moves no due time. Runs in the
// caller's tenant.WithTenant transaction.
type RefundRecheckPolicy interface {
	RecheckAfter(ctx context.Context, order SalesOrder) (time.Duration, error)
}

// RecheckAfter is how long after a refund was paid through the gateway it
// is read again; 0 is off.
func (m WooRefundMethod) RecheckAfter() time.Duration {
	return time.Duration(m.RecheckAfterHours) * time.Hour
}

// ScheduleRecheck sets when a refund paid at paidAt is read again: after
// later, none when after is 0. A refund paid again is checked anew.
func (r *SalesOrderRefund) ScheduleRecheck(paidAt time.Time, after time.Duration) {
	r.RecheckDueAt, r.RecheckedAt = nil, nil
	if after > 0 {
		due := paidAt.Add(after)
		r.RecheckDueAt = &due
	}
}

// RecheckPending: paid automatically, with a due time, not read again yet.
func (r SalesOrderRefund) RecheckPending() bool {
	return r.Dispatch() == DispatchPaidAutomatically && r.RecheckDueAt != nil && r.RecheckedAt == nil
}

// RecheckKind is what reading a paid refund's route again found.
type RecheckKind string

const (
	// RecheckConfirmed: our refund is still there.
	RecheckConfirmed RecheckKind = "confirmed"
	// RecheckDisappeared: it is gone, or failed there.
	RecheckDisappeared RecheckKind = "disappeared"
)

// DecideRecheck says whether the route, read just now, still has r: a
// refund with its reference or carrying its id that moves money.
func DecideRecheck(r SalesOrderRefund, channel ChannelRefunds) RecheckKind {
	for _, c := range channel.Refunds {
		ours := (r.ChannelRefundReference != "" && c.Reference == r.ChannelRefundReference) || (c.OurRefundID != "" && c.OurRefundID == r.ID)
		if ours && c.MovesMoney() {
			return RecheckConfirmed
		}
	}
	return RecheckDisappeared
}

// MarkRechecked: read again at now, still there; it stays paid.
func (r *SalesOrderRefund) MarkRechecked(now time.Time) {
	r.RecheckedAt, r.LastError = &now, ""
}

// DeferRecheck moves the due time to until, saying why (the route could
// not be read); the refund stays as it is.
func (r *SalesOrderRefund) DeferRecheck(until time.Time, reason string) {
	r.RecheckDueAt = &until
	r.SetLastError(reason)
}

// MarkDisappeared: read again at now, the route has the refund no more.
// The customer is owed it again (open, check by hand); the gone channel
// refund is unlinked -- named in LastError -- so staff may send it again
// (the job reads the route first) or pay it by hand. Its invoice payment,
// if any, stays linked: one paid again later is recorded by it.
func (r *SalesOrderRefund) MarkDisappeared(now time.Time) {
	gone := r.ChannelRefundReference
	if r.Reference == gone {
		r.Reference = ""
	}
	r.State, r.PaidOn, r.DispatchState, r.CheckOutcome = RefundStateOpen, nil, DispatchCheckByHand, CheckDisappeared
	r.ChannelRefundReference, r.ChannelAmountMinorUnits = "", nil
	r.RecheckedAt, r.LastCheckedAt, r.NotBefore = &now, &now, nil
	r.SetLastError("the refund " + gone + " is gone from the channel when it was read again: the payment provider may have refused it. " +
		"Check there, then pay the customer back by hand or send it again")
}

// SalesOrderRefundRecheckRepository holds the refunds due to be read
// again. Runs in the caller's tenant.WithTenant transaction, with the
// super-admin bypass (it looks across shops).
type SalesOrderRefundRecheckRepository interface {
	// ClaimRechecks holds, for token until until, at most limit refunds
	// whose recheck is pending and due at now and that no worker holds,
	// soonest due first. Taken with SKIP LOCKED: two workers never get
	// the same refund.
	ClaimRechecks(ctx context.Context, now, until time.Time, token string, limit int) ([]SalesOrderRefund, error)
}
