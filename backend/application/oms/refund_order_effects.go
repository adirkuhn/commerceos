package oms

import (
	"context"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
)

// What a refund changes on its order (#295): the "refund by hand" flag
// while one waits for staff, and the refunded status once one is paid
// back through its route. Shared by the order change replay, the
// refund_dispatch job and staff's refund actions; each runs in the
// caller's transaction.

// orderFieldUpdater is the one order write these need.
type orderFieldUpdater interface {
	Update(ctx context.Context, id string, fields map[string]any) error
}

// refundLister lists an order's refunds.
type refundLister interface {
	ListBySalesOrder(ctx context.Context, salesOrderID string) (omsDomain.SalesOrderRefunds, error)
}

// flagOrderForRefundReview flags the order for a refund staff pay by hand
// (needs_manual_refund_review) and raises
// payments.refund.manual_review_required for refund r.
func flagOrderForRefundReview(ctx context.Context, orders orderFieldUpdater, ob outbox.Repository, order *omsDomain.SalesOrder, r omsDomain.SalesOrderRefund, skuID string) error {
	if err := setRefundReviewFlag(ctx, orders, ob, order, OrderChangeReasonRefundNeedsReview); err != nil {
		return err
	}
	return enqueuePaymentRefundManualReviewRequired(ctx, ob, r, skuID)
}

// setRefundReviewFlag sets needs_manual_refund_review, with an event when
// it was not set.
func setRefundReviewFlag(ctx context.Context, orders orderFieldUpdater, ob eventrecord.Enqueuer, order *omsDomain.SalesOrder, reason string) error {
	if order.NeedsManualRefundReview {
		return nil
	}
	if err := orders.Update(ctx, order.ID, map[string]any{"needs_manual_refund_review": true}); err != nil {
		return err
	}
	order.NeedsManualRefundReview = true
	return eventrecord.Record(ctx, ob, events.SalesOrderUpdated, order.ID,
		eventrecord.Data{"reason": reason}, eventrecord.NewChanges().Set("needs_manual_refund_review", false, true))
}

// markOrderRefundIssued sets the order partially refunded once its route
// paid a refund back (an order refunded or cancelled already keeps its
// status), and raises payments.refund.issued -- the customer hears of a
// refund only once it is confirmed.
func markOrderRefundIssued(ctx context.Context, orders orderFieldUpdater, refunds refundLister, ob outbox.Repository, order *omsDomain.SalesOrder, r omsDomain.SalesOrderRefund, skuID string) error {
	before := order.Status
	switch before {
	case omsDomain.SalesOrderStatusPartiallyRefunded, omsDomain.SalesOrderStatusRefunded, omsDomain.SalesOrderStatusCancelled:
	default:
		if err := orders.Update(ctx, order.ID, map[string]any{"status": string(omsDomain.SalesOrderStatusPartiallyRefunded)}); err != nil {
			return err
		}
		order.Status = omsDomain.SalesOrderStatusPartiallyRefunded
		if err := enqueueSalesOrderStatusChanged(ctx, ob, order.ID, before, order.Status, OrderChangeReasonRefundIssued); err != nil {
			return err
		}
	}
	return tellRefundIssued(ctx, refunds, ob, order, r, skuID)
}

// tellRefundIssued raises payments.refund.issued for refund r, paid back,
// with what the order's refunds add up to now (#342).
func tellRefundIssued(ctx context.Context, refunds refundLister, ob eventrecord.Enqueuer, order *omsDomain.SalesOrder, r omsDomain.SalesOrderRefund, skuID string) error {
	all, err := refunds.ListBySalesOrder(ctx, order.ID)
	if err != nil {
		return err
	}
	return enqueuePaymentRefundIssued(ctx, ob, r, skuID, all.Told(order.TotalMinorUnits))
}

// clearRefundReviewFlag takes needs_manual_refund_review off the order
// once no refund of it is open any more.
func clearRefundReviewFlag(ctx context.Context, orders orderFieldUpdater, refunds refundLister, ob eventrecord.Enqueuer, order *omsDomain.SalesOrder) error {
	if !order.NeedsManualRefundReview {
		return nil
	}
	all, err := refunds.ListBySalesOrder(ctx, order.ID)
	if err != nil {
		return err
	}
	if all.HasOpen() {
		return nil
	}
	if err := orders.Update(ctx, order.ID, map[string]any{"needs_manual_refund_review": false}); err != nil {
		return err
	}
	order.NeedsManualRefundReview = false
	return eventrecord.Record(ctx, ob, events.SalesOrderUpdated, order.ID,
		eventrecord.Data{"reason": OrderChangeReasonRefundPaid},
		eventrecord.NewChanges().Set("needs_manual_refund_review", true, false))
}
