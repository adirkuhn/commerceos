package oms

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// enqueuePaymentRefundIssued writes a payments.refund.issued outbox row for
// refund r, paid back, in the caller's transaction (tenant.WithTenant), so
// the event commits with the write it documents. told is what the order's
// refunds add up to now (#342).
func enqueuePaymentRefundIssued(ctx context.Context, ob eventrecord.Enqueuer, r omsDomain.SalesOrderRefund, skuID string, told omsDomain.RefundTold) error {
	event := events.PaymentRefundIssued{
		Base: events.Base{EventID: idgen.NewV4(), OccurredAt: time.Now()}, TenantID: tenant.IDFromContext(ctx),
		SalesOrderID: r.SalesOrderID, RefundID: r.ID, LineItemID: derefOrEmpty(r.LineItemID), SKUID: skuID, ItemName: r.ItemName,
		Quantity: r.Quantity, AmountMinorUnits: r.AmountMinorUnits, CurrencyCode: r.CurrencyCode,
		RefundedTotalMinorUnits: told.RefundedMinorUnits, RemainingMinorUnits: told.RemainingMinorUnits, Full: told.Full,
	}
	return enqueueEvent(ctx, ob, event.EventName(), event.EventID, event.OccurredAt, event)
}

// enqueuePaymentRefundManualReviewRequired is enqueuePaymentRefundIssued's
// sibling for a refund that waits for staff.
func enqueuePaymentRefundManualReviewRequired(ctx context.Context, ob eventrecord.Enqueuer, r omsDomain.SalesOrderRefund, skuID string) error {
	event := events.PaymentRefundManualReviewRequired{
		Base: events.Base{EventID: idgen.NewV4(), OccurredAt: time.Now()}, TenantID: tenant.IDFromContext(ctx),
		SalesOrderID: r.SalesOrderID, RefundID: r.ID, LineItemID: derefOrEmpty(r.LineItemID), SKUID: skuID, ItemName: r.ItemName,
		Quantity: r.Quantity, AmountMinorUnits: r.AmountMinorUnits, CurrencyCode: r.CurrencyCode,
	}
	return enqueueEvent(ctx, ob, event.EventName(), event.EventID, event.OccurredAt, event)
}

func enqueueEvent(ctx context.Context, ob eventrecord.Enqueuer, subject, eventID string, at time.Time, event any) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	return ob.Enqueue(ctx, subject, eventID, payload, at)
}
