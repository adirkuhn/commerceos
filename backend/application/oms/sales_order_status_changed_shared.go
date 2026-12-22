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

// enqueueSalesOrderStatusChanged writes an oms.sales_order.status_changed
// outbox row in the caller's current transaction -- must be called from
// inside the same tenant.WithTenant block as the write that changed the
// order's Status, so the event and the write commit atomically. Consumers
// (see infrastructure/consumers) use this to push the order's new status to
// whatever channel it came from (WooCommerce today). It carries the status
// before and after, and reason (data.reason) when not empty.
func enqueueSalesOrderStatusChanged(ctx context.Context, outboxRepo eventrecord.Enqueuer, salesOrderID string, before, after omsDomain.SalesOrderStatus, reason string) error {
	event := events.SalesOrderStatusChanged{
		Base:         events.Base{EventID: idgen.NewV4(), OccurredAt: time.Now()},
		TenantID:     tenant.IDFromContext(ctx),
		SalesOrderID: salesOrderID,
		Changes:      map[string]events.FieldChange{"status": {Before: string(before), After: string(after)}},
	}
	if reason != "" {
		event.Data = map[string]any{"reason": reason}
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	return outboxRepo.Enqueue(ctx, event.EventName(), event.EventID, payload, event.OccurredAt)
}
