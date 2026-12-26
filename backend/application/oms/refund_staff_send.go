package oms

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SendRefundInput is staff's "Send through gateway" / "Record in
// WooCommerce" on a refund waiting by hand.
type SendRefundInput struct {
	SalesOrderID string
	RefundID     string
	Mode         omsDomain.RefundSendMode
}

// Send makes a refund staff may send (omsDomain.SalesOrderRefund.
// StaffSendable) pending, with the mode they chose stored on it: the
// refund_dispatch job sends it that way, over the payment method's
// setting and age limit, after reading the route's refunds like any send
// -- one the route has already is matched or checked by hand. Nothing is
// sent here. A failed refund starts a new try (a new idempotency key).
func (d *RefundDispatcher) Send(ctx context.Context, in SendRefundInput) (*omsDomain.SalesOrderRefund, error) {
	if !in.Mode.Valid() {
		return nil, fmt.Errorf("sendSalesOrderRefund: %w", omsDomain.ErrRefundSendModeUnknown)
	}
	var out omsDomain.SalesOrderRefund
	err := tenant.WithTenant(ctx, d.DB, func(ctx context.Context) error {
		r, _, err := d.lockRefund(ctx, in.SalesOrderID, in.RefundID)
		if err != nil {
			return err
		}
		if err := r.StaffSendable(d.now()); err != nil {
			return err
		}
		if _, err := d.Routes.StaffSendRoute(r.Route, in.Mode); err != nil {
			return err
		}
		before := *r
		if before.Dispatch() == omsDomain.DispatchFailed || before.CheckOutcome == omsDomain.CheckDisappeared {
			// A new try: a provider that takes an idempotency key must not
			// answer with the refund it refused.
			r.Retries++
		}
		r.DispatchState, r.CheckOutcome, r.SendMode = omsDomain.DispatchPending, omsDomain.CheckNone, in.Mode
		r.NotBefore, r.ClaimToken, r.ClaimedUntil = nil, "", nil
		if err := d.Refunds.SaveDispatch(ctx, *r); err != nil {
			return err
		}
		out = *r
		return eventrecord.Record(ctx, d.Outbox, events.SalesOrderRefundSendRequested, r.ID,
			eventrecord.Data{"sales_order_id": r.SalesOrderID, "route": r.Route, "mode": string(in.Mode)}, eventrecord.NewChanges().
				Set("dispatch_state", string(before.Dispatch()), string(r.DispatchState)).
				Set("check_outcome", string(before.CheckOutcome), string(r.CheckOutcome)).
				Set("send_mode", string(before.SendMode), string(r.SendMode)).
				Set("retries", before.Retries, r.Retries))
	})
	if err != nil {
		return nil, fmt.Errorf("sendSalesOrderRefund: %w", err)
	}
	return &out, nil
}

// StaffSendModes are the modes staff may send r with now (none when not).
func (d *RefundDispatcher) StaffSendModes(r omsDomain.SalesOrderRefund) []omsDomain.RefundSendMode {
	return d.Routes.StaffSendModes(r, d.now())
}
