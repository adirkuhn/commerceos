package oms

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Reading refunds paid automatically again, when due (#295, part 3; see
// omsDomain.RefundRecheckPolicy). Part of the refund_dispatch job: each
// run holds at most RecheckPerRun due refunds (SKIP LOCKED, with the
// claim token and hold the send uses), reads each one's route without
// sending, and records what it found -- only while it still holds the
// refund and the refund is still paid automatically and due. A read that
// fails never changes the refund: the check moves on.

// How much later a recheck is tried again when the route could not be
// read: soon when it gave no answer, later when the shop refused the
// read (its connection gone, its key refused -- a firewall may do so for
// a while).
const (
	recheckReadBackoff    = time.Hour
	recheckRefusedBackoff = 6 * time.Hour
)

// recheckResult is what reading a due refund's route again ended in.
type recheckResult struct {
	kind   omsDomain.RecheckKind
	until  *time.Time
	reason string
}

// recheckAfter is how long after it was paid r is read again: its
// route's setting now (0 for a route without one).
func (o refundOutcomes) recheckAfter(ctx context.Context, r omsDomain.SalesOrderRefund, order omsDomain.SalesOrder) (time.Duration, error) {
	route, ok := o.Routes.ByKey(r.Route)
	if !ok {
		return 0, nil
	}
	policy, ok := route.(omsDomain.RefundRecheckPolicy)
	if !ok {
		return 0, nil
	}
	after, err := policy.RecheckAfter(ctx, order)
	if err != nil {
		return 0, fmt.Errorf("refund recheck setting: %w", err)
	}
	return after, nil
}

// recheckDue reads the routes of the refunds due to be read again.
//
//events:none claiming only holds the refunds for this worker (claim_token, claimed_until); each recheck raises its own event
func (d *RefundDispatcher) recheckDue(ctx context.Context) error {
	if d.RecheckPerRun <= 0 {
		return nil
	}
	var due []omsDomain.SalesOrderRefund
	now := d.now()
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), d.DB, func(ctx context.Context) error {
		var err error
		due, err = d.Refunds.ClaimRechecks(ctx, now, now.Add(refundClaimHold), d.NewToken(), d.RecheckPerRun)
		return err
	})
	if err != nil {
		return fmt.Errorf("refundDispatch.recheckDue: %w", err)
	}
	for _, r := range due {
		if err := d.recheck(tenant.AsTenant(ctx, r.TenantID), r); err != nil {
			log.Printf("refund_dispatch: recheck refund %s: %v", r.ID, err)
		}
	}
	return nil
}

// recheck reads the route of one refund this worker holds and records
// what it found. A refund whose order can't be loaded is left held: it
// is taken again once the hold ends.
func (d *RefundDispatcher) recheck(ctx context.Context, claimed omsDomain.SalesOrderRefund) error {
	order, _, err := d.read(ctx, claimed.SalesOrderID)
	if err != nil {
		return err
	}
	route, ok := d.Routes.ByKey(claimed.Route)
	if !ok {
		return d.finishRecheck(ctx, claimed, d.deferRecheck(recheckRefusedBackoff, "could not check again: the route "+claimed.Route+" is not known"))
	}
	channel, err := readRoute(ctx, route, *order)
	if err != nil {
		if reason, refused := omsDomain.RefundRefused(err); refused {
			return d.finishRecheck(ctx, claimed, d.deferRecheck(recheckRefusedBackoff, "could not check again, the channel refused the read: "+reason))
		}
		return d.finishRecheck(ctx, claimed, d.deferRecheck(recheckReadBackoff, "could not check again, the channel's refunds could not be read: "+err.Error()))
	}
	return d.finishRecheck(ctx, claimed, recheckResult{kind: omsDomain.DecideRecheck(claimed, channel)})
}

func (d *RefundDispatcher) deferRecheck(after time.Duration, reason string) recheckResult {
	until := d.now().Add(after)
	return recheckResult{until: &until, reason: reason}
}

// finishRecheck records res on the refund, if this worker still holds it
// and it is still due to be read again.
//
//events:delegated applyRecheck -- every outcome raises its own event (recheck_confirmed, disappeared, recheck_deferred)
func (d *RefundDispatcher) finishRecheck(ctx context.Context, claimed omsDomain.SalesOrderRefund, res recheckResult) error {
	err := tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		r, order, err := d.lockRefund(ctx, claimed.SalesOrderID, claimed.ID)
		if err != nil {
			return err
		}
		if r.ClaimToken == "" || r.ClaimToken != claimed.ClaimToken || !r.RecheckPending() {
			return errRefundLost
		}
		return d.applyRecheck(ctx, r, order, res)
	})
	if errors.Is(err, errRefundLost) {
		log.Printf("refund_dispatch: refund %s changed while it was read again; left as it is", claimed.ID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("refundDispatch.finishRecheck: %w", err)
	}
	return nil
}

// applyRecheck records res on r (locked, held by this worker).
func (d *RefundDispatcher) applyRecheck(ctx context.Context, r *omsDomain.SalesOrderRefund, order *omsDomain.SalesOrder, res recheckResult) error {
	before := *r
	now := d.now()
	r.ClaimToken, r.ClaimedUntil = "", nil
	switch {
	case res.until != nil:
		r.DeferRecheck(*res.until, res.reason)
		if err := d.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		return eventrecord.Record(ctx, d.Outbox, events.SalesOrderRefundRecheckDeferred, r.ID,
			eventrecord.Data{"sales_order_id": r.SalesOrderID, "route": r.Route, "reason": res.reason}, eventrecord.NewChanges().
				Set("recheck_due_at", timeText(before.RecheckDueAt), timeText(r.RecheckDueAt)).
				Set("last_error", before.LastError, r.LastError))
	case res.kind == omsDomain.RecheckConfirmed:
		r.MarkRechecked(now)
		if err := d.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		return eventrecord.Record(ctx, d.Outbox, events.SalesOrderRefundRecheckConfirmed, r.ID,
			eventrecord.Data{"sales_order_id": r.SalesOrderID, "route": r.Route, "channel_refund_reference": r.ChannelRefundReference},
			eventrecord.NewChanges().Set("rechecked_at", timeText(before.RecheckedAt), timeText(r.RecheckedAt)).
				Set("last_error", before.LastError, r.LastError))
	case res.kind == omsDomain.RecheckDisappeared:
		r.MarkDisappeared(now)
		if err := d.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, d.Outbox, events.SalesOrderRefundDisappeared, r.ID, eventrecord.Data{
			"sales_order_id": r.SalesOrderID, "route": r.Route, "amount_minor_units": r.AmountMinorUnits, "currency_code": r.CurrencyCode,
			"channel_refund_reference": before.ChannelRefundReference, "invoice_payment_id": r.InvoicePaymentID,
		}, eventrecord.NewChanges().
			Set("state", string(before.State), string(r.State)).
			Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
			Set("check_outcome", string(before.CheckOutcome), string(r.CheckOutcome)).
			Set("paid_on", dateText(before.PaidOn), dateText(r.PaidOn)).
			Set("reference", before.Reference, r.Reference).
			Set("channel_refund_reference", before.ChannelRefundReference, r.ChannelRefundReference).
			Set("rechecked_at", timeText(before.RecheckedAt), timeText(r.RecheckedAt)).
			Set("last_error", before.LastError, r.LastError)); err != nil {
			return err
		}
		return flagOrderForRefundReview(ctx, d.Orders, d.Outbox, order, derefOrEmpty(r.LineItemID), d.skuOf(ctx, *r), r.Quantity, r.AmountMinorUnits)
	}
	return fmt.Errorf("refund recheck %q: unknown", res.kind)
}
