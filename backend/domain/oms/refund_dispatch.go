package oms

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Paying a refund back through the sales channel or payment provider
// (#295, part 2). A refund is saved first, with the order change that made
// it; a background job then asks the refund's route to pay it, outside the
// database transaction, and records the outcome. Money must never leave
// twice: before every send the route's refunds are read, a refund carrying
// our reference is matched instead of sent again, and one that could be
// ours goes to staff ("check by hand").

// DispatchState is where paying a refund back stands. State (open, paid,
// dismissed) keeps saying whether the customer is still owed it; this is
// the finer state staff work from.
type DispatchState string

const (
	// DispatchPending: waiting to be sent through its route, or being sent.
	DispatchPending DispatchState = "pending"
	// DispatchPaidAutomatically: the route confirmed it; reference saved.
	DispatchPaidAutomatically DispatchState = "paid_automatically"
	// DispatchByHand: the order has no automatic route.
	DispatchByHand DispatchState = "by_hand"
	// DispatchFailed: the route refused; LastError says why.
	DispatchFailed DispatchState = "failed"
	// DispatchCheckByHand: unclear whether the route paid; look there
	// before paying.
	DispatchCheckByHand DispatchState = "check_by_hand"
	// DispatchPaidByHand: staff marked it paid.
	DispatchPaidByHand DispatchState = "paid_by_hand"
	// DispatchNotNeeded: staff dismissed it, with a reason.
	DispatchNotNeeded DispatchState = "not_needed"
	// DispatchSettled: the items added with a price while packing cost
	// as much as it, or more (#335): nothing is paid back or sent.
	DispatchSettled DispatchState = "settled"
)

// DispatchStates lists every DispatchState.
func DispatchStates() []DispatchState {
	return []DispatchState{DispatchPending, DispatchPaidAutomatically, DispatchByHand, DispatchFailed,
		DispatchCheckByHand, DispatchPaidByHand, DispatchNotNeeded, DispatchSettled}
}

// IsPaid: one of the two states that record the refund's negative payment.
func (s DispatchState) IsPaid() bool {
	return s == DispatchPaidAutomatically || s == DispatchPaidByHand
}

// RefundStateDismissed: the refund is not needed any more (DispatchNotNeeded).
const RefundStateDismissed RefundState = "dismissed"

// CheckOutcome is what the last read of the route found for a refund in
// DispatchCheckByHand; it decides whether "Try again" is offered.
type CheckOutcome string

const (
	CheckNone CheckOutcome = ""
	// CheckUnclear: a send got no clear answer (timeout, 5xx, 429).
	CheckUnclear CheckOutcome = "unclear"
	// CheckUnreachable: the route's refunds could not be read.
	CheckUnreachable CheckOutcome = "unreachable"
	// CheckCandidate: the route has a refund, not linked to any of ours,
	// that could be this one: Match it, or confirm it is a different one.
	CheckCandidate CheckOutcome = "candidate"
	// CheckTooSoon: nothing found yet, but a request sent last may still
	// be handled late: wait RefundRecheckWait after the last attempt.
	CheckTooSoon CheckOutcome = "too_soon"
	// CheckAmountDiffers: the route confirmed another amount than asked.
	CheckAmountDiffers CheckOutcome = "amount_differs"
	// CheckNotPaid: the route has our refund, recorded without moving
	// money (WooCommerce's "manual" refund).
	CheckNotPaid CheckOutcome = "not_paid"
	// CheckNoneFound: the route answered and has nothing that could be
	// this refund, RefundRecheckWait after the last attempt: "Try again".
	CheckNoneFound CheckOutcome = "none_found"
	// CheckNeverSent: recorded before automatic refunds (or by a release
	// without them); never sent by itself.
	CheckNeverSent CheckOutcome = "never_sent"
)

// RefundRecheckWait is how long after an attempt "no refund found" is
// believed: a request that timed out may still be handled by the route.
const RefundRecheckWait = 30 * time.Minute

// MaxRefundDispatchNoteLength caps the reason staff give to dismiss or undo.
const MaxRefundDispatchNoteLength = 500

var (
	ErrRefundNotRetryable       = errs.New("SALES_ORDER_REFUND_NOT_RETRYABLE", "this refund can't be sent again now: only a failed refund, or one the channel confirmed it has no refund for, is tried again")
	ErrRefundBeingSent          = errs.New("SALES_ORDER_REFUND_BEING_SENT", "this refund is being sent through its channel right now; wait for the answer")
	ErrRefundNotCheckable       = errs.New("SALES_ORDER_REFUND_NOT_CHECKABLE", "this refund has no channel to check")
	ErrRefundNotMatchable       = errs.New("SALES_ORDER_REFUND_NOT_MATCHABLE", "only a refund that is not paid or dismissed can be matched")
	ErrRefundMatchNotFound      = errs.New("SALES_ORDER_REFUND_MATCH_NOT_FOUND", "the channel has no such refund")
	ErrRefundMatchNotPaid       = errs.New("SALES_ORDER_REFUND_MATCH_NOT_PAID", "the channel did not pay this refund (recorded only, failed or still pending); mark the refund as paid by hand once you know how it was paid")
	ErrRefundMatchAmountDiffers = errs.New("SALES_ORDER_REFUND_MATCH_AMOUNT_DIFFERS", "the channel's refund is for another amount; confirm the difference to match it")
	ErrRefundReferenceLinked    = errs.New("SALES_ORDER_REFUND_REFERENCE_LINKED", "this channel refund is linked to another refund already")
	ErrRefundNotUndoable        = errs.New("SALES_ORDER_REFUND_NOT_UNDOABLE", "only a refund marked as paid by hand can be undone")
	ErrRefundUndoPaymentLinked  = errs.New("SALES_ORDER_REFUND_UNDO_PAYMENT_RECORDED", "the refund's payment is on the invoice: remove that payment first")
	ErrRefundNotDismissable     = errs.New("SALES_ORDER_REFUND_NOT_DISMISSABLE", "a paid or dismissed refund can't be dismissed")
	ErrRefundNoteRequired       = errs.New("SALES_ORDER_REFUND_NOTE_REQUIRED", "a reason is required")
	ErrRefundChannelUnreachable = errs.New("SALES_ORDER_REFUND_CHANNEL_UNREACHABLE", "the refund's channel can't be read right now; try again later")
	ErrRefundNoteTooLong        = errs.New("SALES_ORDER_REFUND_NOTE_TOO_LONG", "the reason is at most 500 characters")
)

// ValidateDispatchNote checks a reason staff give to dismiss or undo.
func ValidateDispatchNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return "", ErrRefundNoteRequired
	}
	if len([]rune(note)) > MaxRefundDispatchNoteLength {
		return "", ErrRefundNoteTooLong
	}
	return note, nil
}

// ChannelRefundStatus is how far the route got with one of its refunds.
type ChannelRefundStatus string

const (
	// ChannelRefundPaid: the money was sent back.
	ChannelRefundPaid ChannelRefundStatus = "paid"
	// ChannelRefundPending: accepted, the provider still holds it.
	ChannelRefundPending ChannelRefundStatus = "pending"
	// ChannelRefundFailed: failed or cancelled; no money moved.
	ChannelRefundFailed ChannelRefundStatus = "failed"
	// ChannelRefundRecordedOnly: noted in the channel without moving
	// money (WooCommerce's manual refund).
	ChannelRefundRecordedOnly ChannelRefundStatus = "recorded_only"
)

// ChannelRefund is one refund as the route knows it. Reference is the
// route's own id of it (unique within the route); OurRefundID the
// SalesOrderRefund id we sent along with it, "" for one made in the
// channel's admin or without it.
type ChannelRefund struct {
	Reference        string
	OurRefundID      string
	AmountMinorUnits int64
	CurrencyCode     string
	Status           ChannelRefundStatus
}

// MovesMoney: the refund paid, or may still pay, money back.
func (c ChannelRefund) MovesMoney() bool { return c.Status != ChannelRefundFailed }

// ChannelRefunds is what a route read for one order: its refunds, and what
// the customer paid as the route knows it (nil when it does not say).
type ChannelRefunds struct {
	PaidMinorUnits *int64
	CurrencyCode   string
	Refunds        []ChannelRefund
}

// Find is the route's refund with this reference.
func (c ChannelRefunds) Find(reference string) (ChannelRefund, bool) {
	for _, r := range c.Refunds {
		if r.Reference == reference && reference != "" {
			return r, true
		}
	}
	return ChannelRefund{}, false
}

// RefundRefusedError is a clear "no" from a route (the gateway can't
// refund, the amount is too high, the keys lost access): no automatic
// retry. Any other error from a route is unclear: it may have paid.
type RefundRefusedError struct{ Reason string }

func (e *RefundRefusedError) Error() string { return "refund refused: " + e.Reason }

// RefundRefused reports whether err is a clear refusal, and its reason.
func RefundRefused(err error) (string, bool) {
	var refused *RefundRefusedError
	if errors.As(err, &refused) {
		return refused.Reason, true
	}
	return "", false
}

// RefundRoute is one way to pay an order's refunds back: a sales channel's
// refund API, or the payment provider that took the payment. Each route
// says itself whether it can refund an order; nothing else checks a
// channel's or payment method's name.
type RefundRoute interface {
	// Key names the route; stored on the refund (SalesOrderRefund.Route).
	// Channel refund references are unique within one key.
	Key() string
	// CanRefund says whether this route pays the order's refunds back. It
	// may read where the order came from (ctx carries the tenant); an
	// error means it could not tell, never "no".
	CanRefund(ctx context.Context, order SalesOrder) (bool, error)
	// ReadRefunds is the order's refunds as the route has them, made in
	// CommerceOS or in the channel's own admin. Read before every send.
	ReadRefunds(ctx context.Context, order SalesOrder) (ChannelRefunds, error)
	// Refund asks the route to pay refund back, carrying refund.ID as our
	// reference and refund.IdempotencyKey() where the route takes one. A
	// *RefundRefusedError is a clear refusal; any other error is unclear.
	Refund(ctx context.Context, order SalesOrder, refund SalesOrderRefund) (ChannelRefund, error)
}

// RefundRoutes are the routes known, tried in order: the first that can
// refund an order is its route.
type RefundRoutes []RefundRoute

// RouteFor is the route that refunds order, if any. A route that could
// not tell is an error: the order may have that route.
func (rs RefundRoutes) RouteFor(ctx context.Context, order SalesOrder) (RefundRoute, bool, error) {
	for _, r := range rs {
		ok, err := r.CanRefund(ctx, order)
		if err != nil {
			return nil, false, fmt.Errorf("refund route %s: %w", r.Key(), err)
		}
		if ok {
			return r, true, nil
		}
	}
	return nil, false, nil
}

// ByKey is the route stored on a refund.
func (rs RefundRoutes) ByKey(key string) (RefundRoute, bool) {
	for _, r := range rs {
		if r.Key() == key && key != "" {
			return r, true
		}
	}
	return nil, false
}

// RouteKeyFor is the key of the route that refunds order; "" when none.
func (rs RefundRoutes) RouteKeyFor(ctx context.Context, order SalesOrder) (string, error) {
	r, ok, err := rs.RouteFor(ctx, order)
	if err != nil || !ok {
		return "", err
	}
	return r.Key(), nil
}

// IdempotencyKey is the key a route that takes one is sent: the same for
// every send of one try (a retry after a timeout is deduplicated by the
// provider), a new one after staff choose "Try again". Never the only
// protection: a provider forgets keys after a while.
func (r SalesOrderRefund) IdempotencyKey() string {
	return "commerceos-refund-" + r.ID + "-" + strconv.Itoa(r.Retries)
}

// Dispatch is the refund's dispatch state, read together with State: a
// refund a release without dispatch states marked paid is paid by hand.
func (r SalesOrderRefund) Dispatch() DispatchState {
	switch {
	case r.State == RefundStatePaid && r.DispatchState == DispatchSettled:
		return DispatchSettled
	case r.State == RefundStatePaid && !r.DispatchState.IsPaid():
		return DispatchPaidByHand
	case r.State == RefundStateDismissed:
		return DispatchNotNeeded
	case r.State == RefundStateOpen && (r.DispatchState.IsPaid() || r.DispatchState == DispatchNotNeeded || r.DispatchState == ""):
		return DispatchCheckByHand
	}
	return r.DispatchState
}

// InFlight: a worker holds the refund to send it right now.
func (r SalesOrderRefund) InFlight(now time.Time) bool {
	return r.ClaimedUntil != nil && r.ClaimedUntil.After(now)
}

// CanTryAgain: staff may have it sent again -- failed (a clear refusal),
// or checked by hand once the route confirmed it has no such refund (or
// has it no more: disappeared).
func (r SalesOrderRefund) CanTryAgain() bool {
	switch r.Dispatch() {
	case DispatchFailed:
		return r.Route != ""
	case DispatchCheckByHand:
		return r.Route != "" && (r.CheckOutcome == CheckNoneFound || r.CheckOutcome == CheckCandidate || r.CheckOutcome == CheckDisappeared)
	}
	return false
}

// MaxRefundLastErrorLength caps SalesOrderRefund.LastError (the database
// checks the same).
const MaxRefundLastErrorLength = 2000

// SetLastError stores a route's answer, cut to what the database holds.
func (r *SalesOrderRefund) SetLastError(msg string) {
	if runes := []rune(msg); len(runes) > MaxRefundLastErrorLength {
		msg = string(runes[:MaxRefundLastErrorLength])
	}
	r.LastError = msg
}

// SalesOrderRefundDispatchRepository stores what the refund_dispatch job
// and staff's dispatch actions change. Every method runs in the caller's
// tenant.WithTenant transaction; ClaimNext and DueForCheck look across
// shops and need the super-admin bypass.
type SalesOrderRefundDispatchRepository interface {
	// ClaimNext holds the oldest pending refund due at now (its NotBefore
	// passed) that no worker holds, and no worker holds another refund of
	// its order, for token until until; nil when there is none. Taken
	// with SKIP LOCKED: two workers never get the same refund.
	ClaimNext(ctx context.Context, now, until time.Time, token string) (*SalesOrderRefund, error)
	// DueForCheck are refunds checked by hand that were sent and whose
	// last read was unclear, unreachable or too soon, last read before
	// before; oldest read first, at most limit.
	DueForCheck(ctx context.Context, before time.Time, limit int) ([]SalesOrderRefund, error)
	// SaveDispatch stores the refund's state, payment and dispatch fields.
	SaveDispatch(ctx context.Context, r SalesOrderRefund) error
	// ReferenceLinked says whether another refund of the shop links the
	// route's refund reference already.
	ReferenceLinked(ctx context.Context, route, reference, exceptRefundID string) (bool, error)
}

// IsRefundDispatchRefusal: a refund action refused for the refund's state
// (a conflict, not a validation error).
func IsRefundDispatchRefusal(err error) bool {
	for _, e := range []error{ErrRefundNotRetryable, ErrRefundBeingSent, ErrRefundNotCheckable, ErrRefundNotMatchable,
		ErrRefundReferenceLinked, ErrRefundNotUndoable, ErrRefundUndoPaymentLinked, ErrRefundNotDismissable, ErrRefundNotSendable} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
