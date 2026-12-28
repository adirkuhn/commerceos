package oms

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// OrderChangeReasonRefundPaid is data.reason of the oms.sales_order.updated
// that clears needs_manual_refund_review once no refund is left to pay.
const OrderChangeReasonRefundPaid = "refund_paid"

// How a refund was paid back: data.how of oms.sales_order_refund.paid.
const (
	RefundPaidByHand  = "by_hand"
	RefundPaidChannel = "channel"
	RefundPaidMatched = "matched"
)

// refundActivityLog is the one activity-log call marking a refund paid
// needs.
type refundActivityLog interface {
	Create(ctx context.Context, a *omsDomain.SalesOrderActivity) error
}

// MarkRefundPaidInput is staff's "this refund was paid back".
type MarkRefundPaidInput struct {
	SalesOrderID string
	RefundID     string
	Payment      omsDomain.RefundPayment
	// UserID is who marked it, for the order's activity log.
	UserID string
}

// SalesOrderRefundsUseCase reads an order's refunds (#295) and marks one
// paid back. The order stays in its status: a refund paid back by hand
// changes neither its fulfilment nor what the sales channel was told.
type SalesOrderRefundsUseCase struct {
	db         *gorm.DB
	orders     omsDomain.SalesOrderRepository
	refunds    omsDomain.SalesOrderRefundRepository
	activities refundActivityLog
	outbox     eventrecord.Enqueuer
	// Now is the clock a paid date is checked against (not in the future).
	Now func() time.Time
}

func NewSalesOrderRefundsUseCase(db *gorm.DB, orders omsDomain.SalesOrderRepository, refunds omsDomain.SalesOrderRefundRepository, activities refundActivityLog, outbox eventrecord.Enqueuer) *SalesOrderRefundsUseCase {
	return &SalesOrderRefundsUseCase{db: db, orders: orders, refunds: refunds, activities: activities, outbox: outbox, Now: time.Now}
}

// List is the order's refunds, oldest first.
func (uc *SalesOrderRefundsUseCase) List(ctx context.Context, salesOrderID string) (omsDomain.SalesOrderRefunds, error) {
	var out omsDomain.SalesOrderRefunds
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if _, err := uc.orders.FindByID(ctx, salesOrderID); err != nil {
			return err
		}
		var err error
		out, err = uc.refunds.ListBySalesOrder(ctx, salesOrderID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listSalesOrderRefunds: %w", err)
	}
	return out, nil
}

// Get is one refund, by its id.
func (uc *SalesOrderRefundsUseCase) Get(ctx context.Context, refundID string) (*omsDomain.SalesOrderRefund, error) {
	var out *omsDomain.SalesOrderRefund
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.refunds.FindByID(ctx, refundID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getSalesOrderRefund: %w", err)
	}
	return out, nil
}

// OpenMinorUnits is what each of the orders still owes back, for the
// orders that owe anything.
func (uc *SalesOrderRefundsUseCase) OpenMinorUnits(ctx context.Context, salesOrderIDs []string) (map[string]int64, error) {
	if len(salesOrderIDs) == 0 {
		return map[string]int64{}, nil
	}
	var out map[string]int64
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.refunds.OpenMinorUnitsBySalesOrder(ctx, salesOrderIDs)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("openSalesOrderRefunds: %w", err)
	}
	return out, nil
}

// MarkPaid records the refund paid back, logs it to the order's activity
// and raises oms.sales_order_refund.paid and payments.refund.issued, so
// the customer hears of a refund paid by hand as of one its route paid
// (#342). Once no refund of the order is open, its
// needs_manual_refund_review flag is cleared. A refund paid
// already is returned as it is: marking it twice records one payment.
func (uc *SalesOrderRefundsUseCase) MarkPaid(ctx context.Context, in MarkRefundPaidInput) (*omsDomain.SalesOrderRefund, error) {
	if err := in.Payment.Validate(uc.Now()); err != nil {
		return nil, fmt.Errorf("markSalesOrderRefundPaid: %w", err)
	}
	var refund *omsDomain.SalesOrderRefund
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		order, err := uc.orders.FindByID(ctx, in.SalesOrderID)
		if err != nil {
			return err
		}
		if refund, err = uc.refunds.FindForUpdate(ctx, order.ID, in.RefundID); err != nil {
			return err
		}
		before := *refund
		if refund.IsOpen() && refund.InFlight(uc.Now()) {
			// Its route may be paying it right now: refused, so it is
			// never paid twice.
			return omsDomain.ErrRefundBeingSent
		}
		if !refund.MarkPaid(in.Payment) {
			return nil
		}
		if err := uc.refunds.SavePayment(ctx, *refund); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, uc.outbox, events.SalesOrderRefundPaid, refund.ID, eventrecord.Data{
			"sales_order_id": order.ID, "line_item_id": refund.LineItemID, "amount_minor_units": refund.AmountMinorUnits,
			"currency_code": refund.CurrencyCode, "how": RefundPaidByHand, "route": refund.Route,
		}, eventrecord.NewChanges().
			Set("state", string(before.State), string(refund.State)).
			Set("dispatch_state", string(before.Dispatch()), string(refund.DispatchState)).
			Set("paid_on", dateText(before.PaidOn), dateText(refund.PaidOn)).
			Set("reference", before.Reference, refund.Reference)); err != nil {
			return err
		}
		if err := uc.logPaid(ctx, order.ID, in.UserID, *refund); err != nil {
			return err
		}
		if err := tellRefundIssued(ctx, uc.refunds, uc.outbox, order, *refund, ""); err != nil {
			return err
		}
		return uc.clearReviewFlag(ctx, order)
	})
	if err != nil {
		return nil, fmt.Errorf("markSalesOrderRefundPaid: %w", err)
	}
	return refund, nil
}

func (uc *SalesOrderRefundsUseCase) logPaid(ctx context.Context, salesOrderID, userID string, r omsDomain.SalesOrderRefund) error {
	metadata, err := json.Marshal(map[string]any{
		"refund_id": r.ID, "item_name": r.ItemName, "amount_minor_units": r.AmountMinorUnits,
		"currency_code": r.CurrencyCode, "paid_on": dateText(r.PaidOn), "reference": r.Reference,
	})
	if err != nil {
		return fmt.Errorf("marshal activity metadata: %w", err)
	}
	activity := omsDomain.SalesOrderActivity{
		TenantID: tenant.IDFromContext(ctx), SalesOrderID: salesOrderID, UserID: userID,
		ActivityType: omsDomain.ActivityTypeRefundPaid, Summary: "Refund for " + r.ItemName + " paid back", Metadata: metadata,
	}
	if err := uc.activities.Create(ctx, &activity); err != nil {
		return err
	}
	return recordActivity(ctx, uc.outbox, activity)
}

// clearReviewFlag takes needs_manual_refund_review off the order once no
// refund of it is open any more.
func (uc *SalesOrderRefundsUseCase) clearReviewFlag(ctx context.Context, order *omsDomain.SalesOrder) error {
	return clearRefundReviewFlag(ctx, uc.orders, uc.refunds, uc.outbox, order)
}

// dateText is a calendar date as YYYY-MM-DD, nil for none.
func dateText(d *time.Time) *string {
	if d == nil {
		return nil
	}
	s := d.Format(time.DateOnly)
	return &s
}
