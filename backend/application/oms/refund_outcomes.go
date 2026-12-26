package oms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// refundDispatchStore is the refund storage the dispatch needs.
type refundDispatchStore interface {
	FindForUpdate(ctx context.Context, salesOrderID, refundID string) (*omsDomain.SalesOrderRefund, error)
	ListBySalesOrder(ctx context.Context, salesOrderID string) (omsDomain.SalesOrderRefunds, error)
	omsDomain.SalesOrderRefundDispatchRepository
	omsDomain.SalesOrderRefundRecheckRepository
}

// refundDispatchOrders reads and updates the refund's order.
type refundDispatchOrders interface {
	FindByID(ctx context.Context, id string) (*omsDomain.SalesOrder, error)
	Update(ctx context.Context, id string, fields map[string]any) error
}

// refundLineItemFinder finds the refunded line (for its SKU).
type refundLineItemFinder interface {
	FindByID(ctx context.Context, id string) (*omsDomain.SalesOrderLineItem, error)
}

// RefundDispatchDeps are what the refund_dispatch job and staff's refund
// actions share.
type RefundDispatchDeps struct {
	DB        *gorm.DB
	Refunds   refundDispatchStore
	Orders    refundDispatchOrders
	LineItems refundLineItemFinder
	Outbox    outbox.Repository
	Routes    omsDomain.RefundRoutes
}

// Timings of the dispatch. A hold outlasts the longest route call, so a
// worker never loses its refund while it waits for an answer.
const (
	refundClaimHold   = 10 * time.Minute
	refundCallTimeout = 2 * time.Minute
	refundReadBackoff = 5 * time.Minute
)

// refundOutcome is what reading or calling a route ended in, recorded on
// the refund by apply.
type refundOutcome struct {
	kind       omsDomain.DecisionKind
	check      omsDomain.CheckOutcome
	reason     string
	channel    *omsDomain.ChannelRefund
	candidates []omsDomain.ChannelRefund
	until      *time.Time
	how        string
}

func outcomeOf(d omsDomain.DispatchDecision) refundOutcome {
	return refundOutcome{kind: d.Kind, check: d.Outcome, reason: d.Reason, channel: d.Channel, candidates: d.Candidates, until: d.Until, how: RefundPaidChannel}
}

func outcomeCheck(check omsDomain.CheckOutcome, reason string) refundOutcome {
	return refundOutcome{kind: omsDomain.DecideCheckByHand, check: check, reason: reason}
}

// refundOutcomes records outcomes on refunds: the refund's state, its
// events, and what it changes on its order. Every method runs in the
// caller's tenant.WithTenant transaction.
type refundOutcomes struct {
	RefundDispatchDeps
	now func() time.Time
}

// read loads the refund's order and all its refunds, in a transaction of
// its own.
func (o refundOutcomes) read(ctx context.Context, salesOrderID string) (*omsDomain.SalesOrder, omsDomain.SalesOrderRefunds, error) {
	var order *omsDomain.SalesOrder
	var all omsDomain.SalesOrderRefunds
	err := tenant.WithTenant(ctx, o.DB, func(ctx context.Context) error {
		var err error
		if order, err = o.Orders.FindByID(ctx, salesOrderID); err != nil {
			return err
		}
		all, err = o.Refunds.ListBySalesOrder(ctx, salesOrderID)
		return err
	})
	return order, all, err
}

// readRoute reads the route's refunds of the order, bounded in time.
func readRoute(ctx context.Context, route omsDomain.RefundRoute, order omsDomain.SalesOrder) (omsDomain.ChannelRefunds, error) {
	ctx, cancel := context.WithTimeout(ctx, refundCallTimeout)
	defer cancel()
	return route.ReadRefunds(ctx, order)
}

// apply records out on r (locked by the caller) and on its order.
func (o refundOutcomes) apply(ctx context.Context, r *omsDomain.SalesOrderRefund, order *omsDomain.SalesOrder, out refundOutcome) error {
	before := *r
	now := o.now()
	r.ClaimToken, r.ClaimedUntil = "", nil
	switch out.kind {
	case omsDomain.DecideMatched:
		return o.applyPaid(ctx, before, r, order, *out.channel, out.how)
	case omsDomain.DecideWait:
		r.DispatchState, r.CheckOutcome, r.NotBefore = omsDomain.DispatchPending, omsDomain.CheckNone, out.until
		if out.channel != nil {
			amount := out.channel.AmountMinorUnits
			r.ChannelRefundReference, r.ChannelAmountMinorUnits = out.channel.Reference, &amount
		}
		if out.reason != "" {
			r.SetLastError(out.reason)
		}
		if err := o.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		return eventrecord.Record(ctx, o.Outbox, events.SalesOrderRefundDeferred, r.ID,
			eventrecord.Data{"sales_order_id": r.SalesOrderID, "route": r.Route}, eventrecord.NewChanges().
				Set("not_before", timeText(before.NotBefore), timeText(r.NotBefore)).
				Set("last_error", before.LastError, r.LastError).
				Set("channel_refund_reference", before.ChannelRefundReference, r.ChannelRefundReference))
	case omsDomain.DecideFail:
		r.DispatchState, r.CheckOutcome, r.NotBefore = omsDomain.DispatchFailed, omsDomain.CheckNone, nil
		r.SetLastError(out.reason)
		if err := o.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, o.Outbox, events.SalesOrderRefundFailed, r.ID, eventrecord.Data{
			"sales_order_id": r.SalesOrderID, "route": r.Route, "amount_minor_units": r.AmountMinorUnits,
			"currency_code": r.CurrencyCode, "reason": out.reason,
		}, eventrecord.NewChanges().Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
			Set("last_error", before.LastError, r.LastError)); err != nil {
			return err
		}
		return o.toStaff(ctx, before, *r, order)
	case omsDomain.DecideByHand:
		r.DispatchState, r.CheckOutcome, r.NotBefore = omsDomain.DispatchByHand, omsDomain.CheckNone, nil
		r.SetLastError(out.reason)
		data := eventrecord.Data{"sales_order_id": r.SalesOrderID, "route": r.Route, "reason": out.reason}
		if out.channel != nil {
			amount := out.channel.AmountMinorUnits
			r.ChannelRefundReference, r.ChannelAmountMinorUnits = out.channel.Reference, &amount
			data["channel_amount_minor_units"] = amount
		}
		if err := o.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, o.Outbox, events.SalesOrderRefundHandedToStaff, r.ID, data, eventrecord.NewChanges().
			Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
			Set("last_error", before.LastError, r.LastError).
			Set("channel_refund_reference", before.ChannelRefundReference, r.ChannelRefundReference)); err != nil {
			return err
		}
		return o.toStaff(ctx, before, *r, order)
	case omsDomain.DecideCheckByHand, omsDomain.DecideNoneFound:
		check := out.check
		if out.kind == omsDomain.DecideNoneFound {
			check = omsDomain.CheckNoneFound
		}
		r.DispatchState, r.CheckOutcome, r.LastCheckedAt, r.NotBefore = omsDomain.DispatchCheckByHand, check, &now, nil
		r.SetLastError(out.reason)
		if err := o.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		refs := make([]string, 0, len(out.candidates))
		for _, c := range out.candidates {
			refs = append(refs, c.Reference)
		}
		data := eventrecord.Data{"sales_order_id": r.SalesOrderID, "route": r.Route, "candidate_references": refs}
		if out.channel != nil {
			data["channel_refund_reference"] = out.channel.Reference
			data["channel_amount_minor_units"] = out.channel.AmountMinorUnits
		}
		if err := eventrecord.Record(ctx, o.Outbox, events.SalesOrderRefundCheckNeeded, r.ID, data, eventrecord.NewChanges().
			Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
			Set("check_outcome", string(before.CheckOutcome), string(r.CheckOutcome)).
			Set("last_error", before.LastError, r.LastError).
			Set("last_checked_at", timeText(before.LastCheckedAt), timeText(r.LastCheckedAt))); err != nil {
			return err
		}
		return o.toStaff(ctx, before, *r, order)
	}
	return fmt.Errorf("refund outcome %q: unknown", out.kind)
}

// toStaff flags the order for a refund by hand once a pending refund
// lands in the list.
func (o refundOutcomes) toStaff(ctx context.Context, before, r omsDomain.SalesOrderRefund, order *omsDomain.SalesOrder) error {
	if before.Dispatch() != omsDomain.DispatchPending {
		return nil
	}
	return flagOrderForRefundReview(ctx, o.Orders, o.Outbox, order, derefOrEmpty(r.LineItemID), o.skuOf(ctx, r), r.Quantity, r.AmountMinorUnits)
}

// applyPaid records the route's refund c as this refund paid back: the
// negative invoice payment follows from oms.sales_order_refund.paid (part
// 1), the order becomes partially refunded and the customer is told. A
// route refund linked to another refund already is never taken twice:
// the refund is checked by hand instead.
func (o refundOutcomes) applyPaid(ctx context.Context, before omsDomain.SalesOrderRefund, r *omsDomain.SalesOrderRefund, order *omsDomain.SalesOrder, c omsDomain.ChannelRefund, how string) error {
	linked, err := o.Refunds.ReferenceLinked(ctx, r.Route, c.Reference, r.ID)
	if err != nil {
		return err
	}
	if linked {
		*r = before
		r.ClaimToken, r.ClaimedUntil = "", nil
		return o.apply(ctx, r, order, outcomeCheck(omsDomain.CheckCandidate, "the channel's refund "+c.Reference+" is linked to another refund already"))
	}
	paidOn := dateOnlyUTC(o.now())
	amount := c.AmountMinorUnits
	r.State, r.PaidOn, r.DispatchState = omsDomain.RefundStatePaid, &paidOn, omsDomain.DispatchPaidAutomatically
	if r.Reference == "" {
		r.Reference = c.Reference
	}
	r.ChannelRefundReference, r.ChannelAmountMinorUnits = c.Reference, &amount
	r.CheckOutcome, r.LastError, r.NotBefore = omsDomain.CheckNone, "", nil
	// Read again later when its route says so (a provider may still
	// refuse it): the setting now, so changing it later moves nothing.
	after, err := o.recheckAfter(ctx, *r, *order)
	if err != nil {
		return err
	}
	r.ScheduleRecheck(o.now(), after)
	if err := o.Refunds.SaveDispatch(ctx, *r); err != nil {
		return err
	}
	if err := eventrecord.Record(ctx, o.Outbox, events.SalesOrderRefundPaid, r.ID, eventrecord.Data{
		"sales_order_id": r.SalesOrderID, "line_item_id": r.LineItemID, "amount_minor_units": r.AmountMinorUnits,
		"currency_code": r.CurrencyCode, "how": how, "route": r.Route, "channel_amount_minor_units": amount,
	}, eventrecord.NewChanges().
		Set("state", string(before.State), string(r.State)).
		Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
		Set("paid_on", dateText(before.PaidOn), dateText(r.PaidOn)).
		Set("reference", before.Reference, r.Reference).
		Set("channel_refund_reference", before.ChannelRefundReference, r.ChannelRefundReference).
		Set("recheck_due_at", timeText(before.RecheckDueAt), timeText(r.RecheckDueAt))); err != nil {
		return err
	}
	if err := markOrderRefundIssued(ctx, o.Orders, o.Outbox, order, derefOrEmpty(r.LineItemID), o.skuOf(ctx, *r), r.Quantity, r.AmountMinorUnits); err != nil {
		return err
	}
	return clearRefundReviewFlag(ctx, o.Orders, o.Refunds, o.Outbox, order)
}

// skuOf is the refunded line's SKU, "" when the line or its SKU is gone.
func (o refundOutcomes) skuOf(ctx context.Context, r omsDomain.SalesOrderRefund) string {
	if r.LineItemID == nil || o.LineItems == nil {
		return ""
	}
	li, err := o.LineItems.FindByID(ctx, *r.LineItemID)
	if err != nil || li == nil || li.SKUID == nil {
		return ""
	}
	return *li.SKUID
}

// lockRefund is the refund locked in the caller's transaction, with its
// order.
func (o refundOutcomes) lockRefund(ctx context.Context, salesOrderID, refundID string) (*omsDomain.SalesOrderRefund, *omsDomain.SalesOrder, error) {
	order, err := o.Orders.FindByID(ctx, salesOrderID)
	if err != nil {
		return nil, nil, err
	}
	r, err := o.Refunds.FindForUpdate(ctx, order.ID, refundID)
	if err != nil {
		return nil, nil, err
	}
	return r, order, nil
}

// routeOf is the refund's route; for a refund without one (recorded
// before routes), the order's route now.
func (o refundOutcomes) routeOf(ctx context.Context, r omsDomain.SalesOrderRefund, order omsDomain.SalesOrder) (omsDomain.RefundRoute, bool, error) {
	if r.Route != "" {
		route, ok := o.Routes.ByKey(r.Route)
		return route, ok, nil
	}
	return o.Routes.RouteFor(ctx, order)
}

func dateOnlyUTC(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func timeText(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// errRefundLost: another worker or staff changed the refund meanwhile.
var errRefundLost = errors.New("refund changed meanwhile")
