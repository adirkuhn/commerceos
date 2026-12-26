package oms

import (
	"context"
	"fmt"
	"slices"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Staff's actions on a refund waiting to be paid back (#295, part 2):
// check its route again, try again, match it to a refund made in the
// channel, undo "mark as paid", or dismiss it. Each needs the
// oms.line_item.refund rule (cmd/api/route_access.go). None of them sends
// money itself: "Try again" makes the refund pending, and the
// refund_dispatch job reads the route once more before it sends.

// RefundCheck is a refund after "Check again", with the route's refunds
// that could be it (to Match, or to confirm as different).
type RefundCheck struct {
	Refund     omsDomain.SalesOrderRefund
	Candidates []omsDomain.ChannelRefund
}

// CheckAgain reads the refund's route again, sending nothing.
func (d *RefundDispatcher) CheckAgain(ctx context.Context, salesOrderID, refundID string) (*RefundCheck, error) {
	r, candidates, err := d.check(ctx, salesOrderID, refundID)
	if err != nil {
		return nil, fmt.Errorf("checkSalesOrderRefundAgain: %w", err)
	}
	return &RefundCheck{Refund: *r, Candidates: candidates}, nil
}

// TryAgainInput is staff's "Try again". ConfirmDifferent are the route's
// refunds staff confirmed are not this one (a check found candidates).
type TryAgainInput struct {
	SalesOrderID     string
	RefundID         string
	ConfirmDifferent []string
}

// TryAgain makes a failed refund, or one its route confirmed it has no
// refund for, pending again, with a new idempotency key. Refused for any
// other (paid, dismissed, pending, being sent, unclear): the API holds it,
// not only the screen.
func (d *RefundDispatcher) TryAgain(ctx context.Context, in TryAgainInput) (*omsDomain.SalesOrderRefund, error) {
	var out omsDomain.SalesOrderRefund
	err := tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		r, _, err := d.lockRefund(ctx, in.SalesOrderID, in.RefundID)
		if err != nil {
			return err
		}
		if r.InFlight(d.now()) {
			return omsDomain.ErrRefundBeingSent
		}
		if !r.CanTryAgain() {
			return omsDomain.ErrRefundNotRetryable
		}
		if r.CheckOutcome == omsDomain.CheckCandidate && len(in.ConfirmDifferent) == 0 {
			return omsDomain.ErrRefundNotRetryable
		}
		before := *r
		for _, ref := range in.ConfirmDifferent {
			if ref != "" && !slices.Contains(r.IgnoredChannelRefunds, ref) {
				r.IgnoredChannelRefunds = append(r.IgnoredChannelRefunds, ref)
			}
		}
		if before.Dispatch() == omsDomain.DispatchFailed {
			// The route refused, or the refund it followed failed: no money
			// moved, nothing to wait for or follow.
			r.ChannelRefundReference, r.ChannelAmountMinorUnits = "", nil
		}
		r.DispatchState, r.CheckOutcome, r.Retries = omsDomain.DispatchPending, omsDomain.CheckNone, r.Retries+1
		r.LastAttemptAt, r.NotBefore, r.ClaimToken, r.ClaimedUntil = nil, nil, "", nil
		if err := d.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		out = *r
		return eventrecord.Record(ctx, d.Outbox, events.SalesOrderRefundRetryRequested, r.ID,
			eventrecord.Data{"sales_order_id": r.SalesOrderID, "route": r.Route}, eventrecord.NewChanges().
				Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
				Set("retries", before.Retries, r.Retries).
				Set("ignored_channel_refunds", before.IgnoredChannelRefunds, r.IgnoredChannelRefunds))
	})
	if err != nil {
		return nil, fmt.Errorf("tryAgainSalesOrderRefund: %w", err)
	}
	return &out, nil
}

// MatchInput links a refund to a refund that exists in its route.
// AcceptAmountDifference confirms a route refund of another amount.
type MatchInput struct {
	SalesOrderID           string
	RefundID               string
	Reference              string
	AcceptAmountDifference bool
}

// Match links the refund to the route's refund Reference: paid
// automatically, nothing sent. The route is read first: the refund must
// be there, paid (not only recorded, pending or failed), and not another
// refund's. One route refund is linked to one refund at most (unique in
// the database).
func (d *RefundDispatcher) Match(ctx context.Context, in MatchInput) (*omsDomain.SalesOrderRefund, error) {
	order, all, err := d.read(ctx, in.SalesOrderID)
	if err != nil {
		return nil, fmt.Errorf("matchSalesOrderRefund: %w", err)
	}
	var r *omsDomain.SalesOrderRefund
	for i := range all {
		if all[i].ID == in.RefundID {
			r = &all[i]
		}
	}
	if r == nil {
		return nil, fmt.Errorf("matchSalesOrderRefund: %w", omsDomain.ErrSalesOrderRefundNotFound)
	}
	if err := matchable(*r, d); err != nil {
		return nil, fmt.Errorf("matchSalesOrderRefund: %w", err)
	}
	route, ok, err := d.routeOf(ctx, *r, *order)
	if err != nil {
		return nil, fmt.Errorf("matchSalesOrderRefund: %w: %v", omsDomain.ErrRefundChannelUnreachable, err)
	}
	if !ok {
		return nil, fmt.Errorf("matchSalesOrderRefund: %w", omsDomain.ErrRefundNotCheckable)
	}
	channel, err := readRoute(ctx, route, *order)
	if err != nil {
		return nil, fmt.Errorf("matchSalesOrderRefund: %w: %v", omsDomain.ErrRefundChannelUnreachable, err)
	}
	c, found := channel.Find(in.Reference)
	switch {
	case !found:
		return nil, fmt.Errorf("matchSalesOrderRefund: %w", omsDomain.ErrRefundMatchNotFound)
	case c.Status != omsDomain.ChannelRefundPaid:
		return nil, fmt.Errorf("matchSalesOrderRefund: %w", omsDomain.ErrRefundMatchNotPaid)
	case c.AmountMinorUnits != r.AmountMinorUnits && !in.AcceptAmountDifference:
		return nil, fmt.Errorf("matchSalesOrderRefund: %w (the channel's is %s, the refund %s)", omsDomain.ErrRefundMatchAmountDiffers,
			omsDomain.FormatMinorUnits(c.AmountMinorUnits, c.CurrencyCode), omsDomain.FormatMinorUnits(r.AmountMinorUnits, r.CurrencyCode))
	}
	for _, o := range all {
		if o.ID != r.ID && (c.OurRefundID == o.ID || (o.ChannelRefundReference != "" && o.ChannelRefundReference == c.Reference)) {
			return nil, fmt.Errorf("matchSalesOrderRefund: %w", omsDomain.ErrRefundReferenceLinked)
		}
	}
	var out omsDomain.SalesOrderRefund
	err = tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		locked, order, err := d.lockRefund(ctx, in.SalesOrderID, in.RefundID)
		if err != nil {
			return err
		}
		if err := matchable(*locked, d); err != nil {
			return err
		}
		linked, err := d.Refunds.ReferenceLinked(ctx, route.Key(), c.Reference, locked.ID)
		if err != nil {
			return err
		}
		if linked {
			return omsDomain.ErrRefundReferenceLinked
		}
		locked.Route = route.Key()
		if err := d.apply(ctx, locked, order, refundOutcome{kind: omsDomain.DecideMatched, channel: &c, how: RefundPaidMatched}); err != nil {
			return err
		}
		out = *locked
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("matchSalesOrderRefund: %w", err)
	}
	return &out, nil
}

func matchable(r omsDomain.SalesOrderRefund, d *RefundDispatcher) error {
	if r.InFlight(d.now()) {
		return omsDomain.ErrRefundBeingSent
	}
	if !r.IsOpen() {
		return omsDomain.ErrRefundNotMatchable
	}
	return nil
}

// RefundNoteInput is a refund and staff's reason (undo, dismiss).
type RefundNoteInput struct {
	SalesOrderID string
	RefundID     string
	Note         string
}

// UndoPaid takes back "Mark as paid" clicked by mistake: the refund is
// open again, to be checked by hand. Refused while its negative payment
// is on the invoice (remove that payment first, which also needs any bank
// match taken off), and for a refund its route paid.
func (d *RefundDispatcher) UndoPaid(ctx context.Context, in RefundNoteInput) (*omsDomain.SalesOrderRefund, error) {
	note, err := omsDomain.ValidateDispatchNote(in.Note)
	if err != nil {
		return nil, fmt.Errorf("undoSalesOrderRefundPaid: %w", err)
	}
	var out omsDomain.SalesOrderRefund
	err = tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		r, order, err := d.lockRefund(ctx, in.SalesOrderID, in.RefundID)
		if err != nil {
			return err
		}
		if r.Dispatch() != omsDomain.DispatchPaidByHand {
			return omsDomain.ErrRefundNotUndoable
		}
		if r.InvoicePaymentID != nil {
			return omsDomain.ErrRefundUndoPaymentLinked
		}
		before := *r
		r.State, r.PaidOn, r.Reference = omsDomain.RefundStateOpen, nil, ""
		r.DispatchState, r.CheckOutcome, r.DispatchNote = omsDomain.DispatchCheckByHand, omsDomain.CheckNone, note
		if err := d.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		out = *r
		if err := eventrecord.Record(ctx, d.Outbox, events.SalesOrderRefundPaymentReverted, r.ID, eventrecord.Data{
			"sales_order_id": r.SalesOrderID, "amount_minor_units": r.AmountMinorUnits, "currency_code": r.CurrencyCode,
		}, eventrecord.NewChanges().
			Set("state", string(before.State), string(r.State)).
			Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
			Set("paid_on", dateText(before.PaidOn), dateText(r.PaidOn)).
			Set("reference", before.Reference, r.Reference).
			Set("dispatch_note", before.DispatchNote, r.DispatchNote)); err != nil {
			return err
		}
		return setRefundReviewFlag(ctx, d.Orders, d.Outbox, order, OrderChangeReasonRefundNeedsReview)
	})
	if err != nil {
		return nil, fmt.Errorf("undoSalesOrderRefundPaid: %w", err)
	}
	return &out, nil
}

// Dismiss marks a refund not needed (the customer took another product):
// never sent afterwards, also not by a job that took it earlier (it holds
// the refund only while pending). Refused for a refund paid, dismissed or
// being sent.
func (d *RefundDispatcher) Dismiss(ctx context.Context, in RefundNoteInput) (*omsDomain.SalesOrderRefund, error) {
	note, err := omsDomain.ValidateDispatchNote(in.Note)
	if err != nil {
		return nil, fmt.Errorf("dismissSalesOrderRefund: %w", err)
	}
	var out omsDomain.SalesOrderRefund
	err = tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		r, order, err := d.lockRefund(ctx, in.SalesOrderID, in.RefundID)
		if err != nil {
			return err
		}
		if r.InFlight(d.now()) {
			return omsDomain.ErrRefundBeingSent
		}
		if !r.IsOpen() {
			return omsDomain.ErrRefundNotDismissable
		}
		before := *r
		r.State, r.DispatchState, r.CheckOutcome, r.DispatchNote = omsDomain.RefundStateDismissed, omsDomain.DispatchNotNeeded, omsDomain.CheckNone, note
		r.NotBefore, r.ClaimToken, r.ClaimedUntil = nil, "", nil
		if err := d.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		out = *r
		if err := eventrecord.Record(ctx, d.Outbox, events.SalesOrderRefundDismissed, r.ID, eventrecord.Data{
			"sales_order_id": r.SalesOrderID, "amount_minor_units": r.AmountMinorUnits, "currency_code": r.CurrencyCode,
		}, eventrecord.NewChanges().
			Set("state", string(before.State), string(r.State)).
			Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
			Set("dispatch_note", before.DispatchNote, r.DispatchNote)); err != nil {
			return err
		}
		return clearRefundReviewFlag(ctx, d.Orders, d.Refunds, d.Outbox, order)
	})
	if err != nil {
		return nil, fmt.Errorf("dismissSalesOrderRefund: %w", err)
	}
	return &out, nil
}
