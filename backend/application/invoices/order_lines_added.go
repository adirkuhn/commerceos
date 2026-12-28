package invoices

import (
	"context"
	"errors"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// OrderLineAdded brings an order's draft invoice up to date with a line
// added to the order after the draft was made -- an item added while
// picking or packing (#335): a draft the shop never edited gets its lines
// from the order again, so the added item is invoiced and the refunds it
// came off stay netted. A draft edited by hand keeps the shop's lines; an
// issued invoice is never changed: the item goes on the credit note of the
// order's refunds, or the shop is told to invoice it (added_after_issue.go,
// #337). Run again it changes nothing new.
func (s *Service) OrderLineAdded(ctx context.Context, salesOrderID, lineItemID string) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		found, err := s.repo.FindBySalesOrder(ctx, salesOrderID)
		if errors.Is(err, invoices.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		inv, err := s.lockForOrderPayment(ctx, *found)
		if err != nil {
			return err
		}
		if !inv.RefreshableFromOrder() {
			return s.lineAddedAfterIssue(ctx, inv, salesOrderID, lineItemID)
		}
		return s.refreshDraftFromOrder(ctx, inv, salesOrderID, events.InvoiceOrderLinesApplied,
			eventrecord.Data{"sales_order_id": salesOrderID, "line_item_id": lineItemID})
	})
	if err != nil {
		return fmt.Errorf("invoiceOrderLineAdded: %w", err)
	}
	return nil
}
