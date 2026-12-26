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
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// RefundDispatcher is the refund_dispatch job (#295, part 2): it pays
// pending refunds back through their route, one at a time, and reads
// unclear ones again. Money never leaves twice:
//
//  1. A refund is held by one worker (ClaimNext, SKIP LOCKED) for longer
//     than the slowest route call; one order's refunds one at a time.
//  2. Before every send -- the first one too -- the route's refunds of
//     the order are read. If that read fails nothing is sent. A refund
//     there with our reference is matched (paid automatically); one that
//     could be ours goes to staff (check by hand); what is left to refund
//     must cover it (omsDomain.DecideDispatch).
//  3. The attempt is stored before the request goes out, outside any
//     transaction: after a crash the next worker reads the route first
//     and waits RefundRecheckWait before it believes "no refund found".
//  4. A clear refusal fails the refund (no retry by itself); no clear
//     answer (timeout, 5xx, 429) makes it check by hand. The answer is
//     stored, never dropped.
//
// One refund failing never blocks the others: it is logged, and the
// refund is taken again once its hold ends.
type RefundDispatcher struct {
	refundOutcomes
	// NewToken makes a claim token; MaxPerRun bounds one run (refunds
	// waiting after a long outage go out gradually).
	NewToken    func() string
	MaxPerRun   int
	CheckEvery  time.Duration
	CheckPerRun int
	// RecheckPerRun bounds the refunds paid automatically read again in
	// one run (refund_recheck.go).
	RecheckPerRun int
}

func NewRefundDispatcher(deps RefundDispatchDeps) *RefundDispatcher {
	return &RefundDispatcher{
		refundOutcomes: refundOutcomes{RefundDispatchDeps: deps, now: time.Now},
		NewToken:       idgen.NewV4, MaxPerRun: 50, CheckEvery: 15 * time.Minute, CheckPerRun: 20, RecheckPerRun: 20,
	}
}

// WithClock sets the clock (tests).
func (d *RefundDispatcher) WithClock(now func() time.Time) *RefundDispatcher {
	d.now = now
	return d
}

// Run sends what is pending, then reads again the refunds a send left
// unclear, then those paid automatically that are due to be read again.
func (d *RefundDispatcher) Run(ctx context.Context) error {
	var errs []error
	for i := 0; i < d.MaxPerRun; i++ {
		claimed, err := d.claim(ctx)
		if err != nil {
			errs = append(errs, err)
			break
		}
		if claimed == nil {
			break
		}
		if err := d.Dispatch(tenant.AsTenant(ctx, claimed.TenantID), *claimed); err != nil {
			log.Printf("refund_dispatch: refund %s: %v", claimed.ID, err)
		}
	}
	due, err := d.dueForCheck(ctx)
	if err != nil {
		errs = append(errs, err)
	}
	for _, r := range due {
		if _, _, err := d.check(tenant.AsTenant(ctx, r.TenantID), r.SalesOrderID, r.ID); err != nil {
			log.Printf("refund_dispatch: check refund %s: %v", r.ID, err)
		}
	}
	if err := d.recheckDue(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// claim takes the oldest pending refund for this worker.
//
//events:none claiming only holds a refund for one worker (claim_token, claimed_until); every outcome of the send raises its own event
func (d *RefundDispatcher) claim(ctx context.Context) (*omsDomain.SalesOrderRefund, error) {
	var out *omsDomain.SalesOrderRefund
	now := d.now()
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), d.DB, func(ctx context.Context) error {
		var err error
		out, err = d.Refunds.ClaimNext(ctx, now, now.Add(refundClaimHold), d.NewToken())
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("refundDispatch.claim: %w", err)
	}
	return out, nil
}

func (d *RefundDispatcher) dueForCheck(ctx context.Context) ([]omsDomain.SalesOrderRefund, error) {
	var out []omsDomain.SalesOrderRefund
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), d.DB, func(ctx context.Context) error {
		var err error
		out, err = d.Refunds.DueForCheck(ctx, d.now().Add(-d.CheckEvery), d.CheckPerRun)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("refundDispatch.dueForCheck: %w", err)
	}
	return out, nil
}

// Dispatch handles one refund this worker holds (claimed.ClaimToken).
func (d *RefundDispatcher) Dispatch(ctx context.Context, claimed omsDomain.SalesOrderRefund) error {
	order, all, err := d.read(ctx, claimed.SalesOrderID)
	if err != nil {
		return fmt.Errorf("refundDispatch: %w", err)
	}
	route, ok := d.Routes.ByKey(claimed.Route)
	can := false
	if ok {
		if can, err = route.CanRefund(ctx, *order); err != nil {
			until := d.now().Add(refundReadBackoff)
			return d.finish(ctx, claimed, refundOutcome{kind: omsDomain.DecideWait, until: &until,
				reason: "could not tell whether the order can still be refunded through " + claimed.Route + ", nothing sent: " + err.Error()})
		}
	}
	if !can {
		return d.finish(ctx, claimed, refundOutcome{kind: omsDomain.DecideFail,
			reason: "the order can't be refunded through " + claimed.Route + " any more (the connection or shop changed)"})
	}
	policy, err := d.sendDecision(ctx, route, *order, claimed)
	if err != nil {
		until := d.now().Add(refundReadBackoff)
		return d.finish(ctx, claimed, refundOutcome{kind: omsDomain.DecideWait, until: &until,
			reason: "could not read how refunds through " + claimed.Route + " are paid back, nothing sent: " + err.Error()})
	}
	channel, err := readRoute(ctx, route, *order)
	if err != nil {
		if reason, refused := omsDomain.RefundRefused(err); refused {
			return d.finish(ctx, claimed, refundOutcome{kind: omsDomain.DecideFail, reason: reason})
		}
		until := d.now().Add(refundReadBackoff)
		return d.finish(ctx, claimed, refundOutcome{kind: omsDomain.DecideWait, until: &until,
			reason: "could not read the channel's refunds, nothing sent: " + err.Error()})
	}
	decision := omsDomain.DecideDispatch(omsDomain.DispatchInput{
		Mode: omsDomain.ModeSend, Order: *order, Refund: claimed, Others: all, Channel: channel, Now: d.now(),
	})
	if decision.Kind != omsDomain.DecideSend {
		return d.finish(ctx, claimed, recorded(outcomeOf(decision), policy))
	}
	if !policy.Send {
		// Only once the route was read and has nothing that is or could
		// be this refund: one sent before (a crash, a timeout) is matched
		// or checked above, never handed to staff to pay a second time.
		return d.finish(ctx, claimed, refundOutcome{kind: omsDomain.DecideByHand, reason: "not sent: " + policy.Reason})
	}
	return d.send(ctx, claimed, *order, route, decision.Remaining, policy)
}

// sendDecision is the route's policy for the order, read again right
// before every send in a transaction of its own (the shop may have changed
// it since the refund was recorded). A route without one sends. A refund
// staff chose to send (SendMode) goes as they chose, over the policy; the
// route's refunds are read before it all the same.
func (d *RefundDispatcher) sendDecision(ctx context.Context, route omsDomain.RefundRoute, order omsDomain.SalesOrder, refund omsDomain.SalesOrderRefund) (omsDomain.RefundSendDecision, error) {
	if refund.SendMode.Valid() {
		return refund.SendMode.Decision(), nil
	}
	policy, ok := route.(omsDomain.RefundSendPolicy)
	if !ok {
		return omsDomain.RefundSendDecision{Send: true}, nil
	}
	var out omsDomain.RefundSendDecision
	err := tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		var err error
		out, err = policy.SendDecision(ctx, order, d.now())
		return err
	})
	return out, err
}

// recorded: a refund sent only to be recorded (policy.RecordOnly) that the
// route holds as recorded without paying is what the shop asked for, not
// unclear: staff pay the customer themselves, the route's refund linked.
func recorded(out refundOutcome, policy omsDomain.RefundSendDecision) refundOutcome {
	if !policy.RecordOnly || out.kind != omsDomain.DecideCheckByHand || out.check != omsDomain.CheckNotPaid || out.channel == nil {
		return out
	}
	return refundOutcome{kind: omsDomain.DecideByHand, channel: out.channel,
		reason: "recorded in the channel as refund " + out.channel.Reference + " without moving money: pay the customer yourself, then mark it paid"}
}

// send stores the attempt, then asks the route to pay, outside any
// transaction, and records the answer.
func (d *RefundDispatcher) send(ctx context.Context, claimed omsDomain.SalesOrderRefund, order omsDomain.SalesOrder, route omsDomain.RefundRoute, remaining int64, policy omsDomain.RefundSendDecision) error {
	sending, err := d.beginSend(ctx, claimed, remaining)
	if errors.Is(err, errRefundLost) {
		return nil
	}
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, refundCallTimeout)
	got, err := route.Refund(callCtx, order, sending)
	cancel()
	if err != nil {
		if reason, refused := omsDomain.RefundRefused(err); refused {
			return d.finish(ctx, sending, refundOutcome{kind: omsDomain.DecideFail, reason: reason})
		}
		return d.finish(ctx, sending, outcomeCheck(omsDomain.CheckUnclear, "no clear answer from the channel, it may have paid: "+err.Error()))
	}
	return d.finish(ctx, sending, recorded(outcomeOf(omsDomain.DecideConfirmed(sending, got, d.now())), policy))
}

// beginSend counts the attempt, in a transaction of its own, while this
// worker still holds the refund.
func (d *RefundDispatcher) beginSend(ctx context.Context, claimed omsDomain.SalesOrderRefund, remaining int64) (omsDomain.SalesOrderRefund, error) {
	var out omsDomain.SalesOrderRefund
	err := tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		r, err := d.Refunds.FindForUpdate(ctx, claimed.SalesOrderID, claimed.ID)
		if err != nil {
			return err
		}
		if !holds(*r, claimed) {
			return errRefundLost
		}
		before := *r
		now := d.now()
		r.Attempts, r.LastAttemptAt = r.Attempts+1, &now
		if err := d.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		out = *r
		return eventrecord.Record(ctx, d.Outbox, events.SalesOrderRefundSent, r.ID, eventrecord.Data{
			"sales_order_id": r.SalesOrderID, "route": r.Route, "amount_minor_units": r.AmountMinorUnits,
			"currency_code": r.CurrencyCode, "remaining_minor_units": remaining,
		}, eventrecord.NewChanges().Set("attempts", before.Attempts, r.Attempts).
			Set("last_attempt_at", timeText(before.LastAttemptAt), timeText(r.LastAttemptAt)))
	})
	if err != nil {
		return omsDomain.SalesOrderRefund{}, fmt.Errorf("refundDispatch.beginSend: %w", err)
	}
	return out, nil
}

// finish records out on the refund, if this worker still holds it. One
// that another worker took over (this hold ended) is left to that worker,
// which reads the route first.
func (d *RefundDispatcher) finish(ctx context.Context, claimed omsDomain.SalesOrderRefund, out refundOutcome) error {
	err := tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		r, order, err := d.lockRefund(ctx, claimed.SalesOrderID, claimed.ID)
		if err != nil {
			return err
		}
		if !holds(*r, claimed) {
			return errRefundLost
		}
		return d.apply(ctx, r, order, out)
	})
	if errors.Is(err, errRefundLost) {
		log.Printf("refund_dispatch: refund %s changed while it was sent; left to whoever holds it (%s)", claimed.ID, out.kind)
		return nil
	}
	if err != nil {
		return fmt.Errorf("refundDispatch.finish: %w", err)
	}
	return nil
}

// holds: r is still pending and held with claimed's token.
func holds(r, claimed omsDomain.SalesOrderRefund) bool {
	return r.Dispatch() == omsDomain.DispatchPending && r.ClaimToken != "" && r.ClaimToken == claimed.ClaimToken
}

// check reads the refund's route again, without ever sending: "Check
// again", and the job for refunds a send left unclear. It returns the
// refund as recorded and the route's refunds that could be it.
func (d *RefundDispatcher) check(ctx context.Context, salesOrderID, refundID string) (*omsDomain.SalesOrderRefund, []omsDomain.ChannelRefund, error) {
	order, all, err := d.read(ctx, salesOrderID)
	if err != nil {
		return nil, nil, err
	}
	var r *omsDomain.SalesOrderRefund
	for i := range all {
		if all[i].ID == refundID {
			r = &all[i]
		}
	}
	if r == nil {
		return nil, nil, omsDomain.ErrSalesOrderRefundNotFound
	}
	if err := checkable(*r, d.now()); err != nil {
		return nil, nil, err
	}
	route, ok, err := d.routeOf(ctx, *r, *order)
	if err != nil {
		return nil, nil, fmt.Errorf("checkSalesOrderRefund: %w: %v", omsDomain.ErrRefundChannelUnreachable, err)
	}
	if !ok {
		return nil, nil, omsDomain.ErrRefundNotCheckable
	}
	var out refundOutcome
	channel, err := readRoute(ctx, route, *order)
	if err != nil {
		out = outcomeCheck(omsDomain.CheckUnreachable, "could not read the channel's refunds: "+err.Error())
	} else {
		probe := *r
		probe.Route = route.Key()
		out = outcomeOf(omsDomain.DecideDispatch(omsDomain.DispatchInput{
			Mode: omsDomain.ModeCheck, Order: *order, Refund: probe, Others: all, Channel: channel, Now: d.now(),
		}))
	}
	var saved omsDomain.SalesOrderRefund
	err = tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		locked, order, err := d.lockRefund(ctx, salesOrderID, refundID)
		if err != nil {
			return err
		}
		if locked.Dispatch() != r.Dispatch() || checkable(*locked, d.now()) != nil {
			return errRefundLost
		}
		locked.Route = route.Key()
		if err := d.apply(ctx, locked, order, out); err != nil {
			return err
		}
		saved = *locked
		return nil
	})
	if errors.Is(err, errRefundLost) {
		return nil, nil, omsDomain.ErrRefundBeingSent
	}
	if err != nil {
		return nil, nil, fmt.Errorf("checkSalesOrderRefund: %w", err)
	}
	return &saved, out.candidates, nil
}

// checkable: a refund staff wait on (failed, check by hand) that no
// worker holds.
func checkable(r omsDomain.SalesOrderRefund, now time.Time) error {
	if r.InFlight(now) {
		return omsDomain.ErrRefundBeingSent
	}
	switch r.Dispatch() {
	case omsDomain.DispatchCheckByHand, omsDomain.DispatchFailed:
		return nil
	}
	return omsDomain.ErrRefundNotCheckable
}
