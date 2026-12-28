package oms

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	invapp "github.com/adirkuhn/commerceos/application/inventory"
	"github.com/adirkuhn/commerceos/domain/events"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/outbox"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// changeMarker records that a staged change has been applied -- the picking
// or packing scan repository, whichever the change came from.
type changeMarker interface {
	MarkReplayed(ctx context.Context, id string, replayedAt time.Time) error
	// MarkShippedWithout marks a substitute or extra item applied that
	// staff chose to ship without (StockShortfallWithoutItem), so the
	// session keeps that nothing replaced the line or was added.
	MarkShippedWithout(ctx context.Context, id string, replayedAt time.Time) error
}

// OrderChangeApplier makes staged order changes (domain/oms.StagedChange)
// real when a picking or packing session completes: substitutes reverse the
// original line's stock and decrement the substitute's, freebies/new items
// become line items with their own stock movements, refunds go through the
// refund's route by the refund_dispatch job, or wait for staff). Shared by
// CompletePickingUseCase and CompletePackingUseCase -- the rules don't depend
// on which step the change was recorded in.
type OrderChangeApplier struct {
	db              *gorm.DB
	salesOrderRepo  omsDomain.SalesOrderRepository
	lineItemRepo    omsDomain.SalesOrderLineItemRepository
	linkRepo        omsDomain.SalesOrderLineItemStockMovementRepository
	addLineItem     addLineItemForPickCompletionUC
	recordMovement  recordSaleMovementUC
	reverseMovement movementReverser
	stockChecker    stockAvailabilityChecker
	skuRepo         skuFinderForShortfallNames
	outboxRepo      outbox.Repository
	refundRoutes    refundRouteFinder
	refundRepo      omsDomain.SalesOrderRefundRepository
}

func NewOrderChangeApplier(
	db *gorm.DB,
	salesOrderRepo omsDomain.SalesOrderRepository,
	lineItemRepo omsDomain.SalesOrderLineItemRepository,
	linkRepo omsDomain.SalesOrderLineItemStockMovementRepository,
	addLineItem addLineItemForPickCompletionUC,
	recordMovement recordSaleMovementUC,
	reverseMovement movementReverser,
	stockChecker stockAvailabilityChecker,
	skuRepo skuFinderForShortfallNames,
	outboxRepo outbox.Repository,
	refundRoutes refundRouteFinder,
	refundRepo omsDomain.SalesOrderRefundRepository,
) *OrderChangeApplier {
	return &OrderChangeApplier{
		db: db, salesOrderRepo: salesOrderRepo, lineItemRepo: lineItemRepo, linkRepo: linkRepo,
		addLineItem: addLineItem, recordMovement: recordMovement, reverseMovement: reverseMovement,
		stockChecker: stockChecker, skuRepo: skuRepo, outboxRepo: outboxRepo, refundRoutes: refundRoutes,
		refundRepo: refundRepo,
	}
}

// CheckStockShortfalls dry-runs every unapplied substitute/freebie/new-item
// change that doesn't already have a Resolution, so staff get a decision
// instead of a hard failure. Never writes anything.
func (a *OrderChangeApplier) CheckStockShortfalls(ctx context.Context, warehouseID string, changes []omsDomain.StagedChange, resolutions map[string]StockShortfallResolution) ([]StockShortfall, error) {
	var shortfalls []StockShortfall
	for _, s := range changes {
		if s.ReplayedAt != nil {
			continue
		}
		if s.Action != omsDomain.ChangeSubstitute && s.Action != omsDomain.ChangeFreebie && s.Action != omsDomain.ChangeNewItem {
			continue
		}
		if _, resolved := resolutions[s.ID]; resolved {
			continue
		}
		short, err := a.stockChecker.CheckAvailability(ctx, s.SKUID, warehouseID, s.Quantity)
		if err != nil {
			return nil, err
		}
		if short <= 0 {
			continue
		}
		shortfalls = append(shortfalls, StockShortfall{
			ScanID: s.ID, SKUID: s.SKUID, Name: a.shortfallName(ctx, s), Needed: s.Quantity, Short: short,
		})
	}
	return shortfalls, nil
}

func (a *OrderChangeApplier) shortfallName(ctx context.Context, s omsDomain.StagedChange) string {
	if s.Action == omsDomain.ChangeFreebie || s.Action == omsDomain.ChangeNewItem {
		if s.Reason != "" {
			return s.Reason
		}
	}
	sku, err := a.skuRepo.FindByID(ctx, s.SKUID)
	if err != nil || sku == nil {
		return s.SKUID
	}
	return sku.SKUCode
}

// Apply makes every unapplied change real -- substitutes, extra items,
// refunds -- marking each applied through marker as it commits, so a retry
// after a partial failure never applies one twice. source labels the stock
// movements' reason (e.g. "picking session <id>").
// OrderChangeStep is which fulfilment step staged the changes --
// data.source of oms.sales_order_line_item.substituted.
type OrderChangeStep string

const (
	OrderChangeStepPicking OrderChangeStep = "picking"
	OrderChangeStepPacking OrderChangeStep = "packing"
)

// Reasons the applier changes an order while replaying a refund.
const (
	OrderChangeReasonRefundIssued      = "refund_issued"
	OrderChangeReasonRefundNeedsReview = "refund_needs_review"
)

func (a *OrderChangeApplier) Apply(ctx context.Context, step OrderChangeStep, source string, order *omsDomain.SalesOrder, lineItems []omsDomain.SalesOrderLineItem, changes []omsDomain.StagedChange, resolutions map[string]StockShortfallResolution, marker changeMarker) error {
	salesOrderID, warehouseID := order.ID, order.WarehouseID
	lineItemsByID := make(map[string]omsDomain.SalesOrderLineItem, len(lineItems))
	for _, li := range lineItems {
		lineItemsByID[li.ID] = li
	}

	handledSubstituteLines := make(map[string]bool)
	handledScanIDs := make(map[string]bool)
	// refundTotals seeds lazily from each line item's own already-persisted
	// RefundedQuantity/RefundedAmountMinorUnits on first touch, then
	// accumulates in memory across however many Refund scans land on the
	// same line within this one replay call -- see replayRefund's doc.
	refundTotals := make(map[string]refundTotal)

	// What the refunds pay back once the items added with a price are
	// taken off (#335), settled over every change of the session -- the
	// ones an earlier attempt applied too, so a retry gives each refund
	// the same share.
	shippedWithout := func(id string) bool { return resolutions[id] == StockShortfallWithoutItem }
	money := omsDomain.Settle(changes, lineItems, shippedWithout, omsDomain.UnitPriceTimesQuantity)
	if refundsAndAddedItems(changes) {
		if err := tenant.WithTenant(ctx, a.db, func(ctx context.Context) error {
			added, err := addedAmounts(ctx, a.addLineItem, changes)
			if err != nil {
				return err
			}
			money = omsDomain.Settle(changes, lineItems, shippedWithout, added)
			return nil
		}); err != nil {
			return fmt.Errorf("apply: settle refunds: %w", err)
		}
	}

	for _, s := range changes {
		// Already applied by an earlier Finish attempt on this session, or
		// by replaySubstituteGroup earlier in this same pass -- skip
		// re-applying it.
		if s.ReplayedAt != nil || handledScanIDs[s.ID] {
			continue
		}

		switch s.Action {
		case omsDomain.ChangeSubstitute:
			lineItemID := derefOrEmpty(s.LineItemID)
			li, ok := lineItemsByID[lineItemID]
			if !ok {
				return omsDomain.ErrLineItemNotOnOrder
			}
			if handledSubstituteLines[lineItemID] {
				continue
			}
			handledSubstituteLines[lineItemID] = true
			if err := a.replaySubstituteGroup(ctx, step, source, order.ID, warehouseID, li, changes, resolutions, handledScanIDs, marker); err != nil {
				return err
			}

		case omsDomain.ChangeRefund:
			lineItemID := derefOrEmpty(s.LineItemID)
			li, ok := lineItemsByID[lineItemID]
			if !ok {
				return omsDomain.ErrLineItemNotOnOrder
			}
			share, ok := money.PerRefund[s.ID]
			if !ok {
				share = omsDomain.RefundShare{GoodsMinor: li.RefundAmount(s.Quantity), PayMinor: li.RefundAmount(s.Quantity)}
			}
			if err := a.replayRefund(ctx, order, li, s, share, refundTotals, marker); err != nil {
				return err
			}

		case omsDomain.ChangeFreebie, omsDomain.ChangeNewItem:
			if resolutions[s.ID] == StockShortfallWithoutItem {
				// Staff chose to ship without this extra item -- it's
				// never created and nothing is ever decremented for it.
				if err := a.markShippedWithout(ctx, marker, s.ID); err != nil {
					return err
				}
				continue
			}
			price := int64(0)
			if s.PriceMinorUnits != nil {
				price = *s.PriceMinorUnits
			}
			newLI, err := a.addLineItem.Execute(ctx, AddSalesOrderLineItemInput{
				SalesOrderID: salesOrderID, SKUID: s.SKUID, Name: s.Reason, Quantity: s.Quantity, PriceMinorUnits: price,
			})
			if err != nil {
				return err
			}
			movements, err := a.recordMovement.Execute(ctx, invapp.AllocateSaleStockInput{
				SKUID: s.SKUID, WarehouseID: warehouseID, Type: invDomain.MovementTypeSale,
				Quantity: s.Quantity, Reason: fmt.Sprintf("%s %s", source, s.Action), OccurredAt: s.ScannedAt,
				ReconcileShortfall: resolutions[s.ID] == StockShortfallWithItem,
			})
			if err != nil {
				return err
			}
			for _, m := range movements {
				if err := linkLineItemMovement(ctx, a.db, a.linkRepo, newLI.ID, m); err != nil {
					return err
				}
			}
			if err := freezeCostAtSale(ctx, a.db, a.lineItemRepo, a.skuRepo, newLI.ID, s.SKUID, s.Quantity); err != nil {
				return err
			}
			if err := a.markApplied(ctx, marker, s.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// replaySubstituteGroup handles every unreplayed Substitute row for one
// original line item together, exactly once per replay call -- see
// replay's call site, guarded by handledSubstituteLines so a line with N
// Substitute rows never has its original stock reversed more than once.
// Reverses the original line's stock ONCE, summing OriginalQtyCovered only
// across rows in the group whose own ReturnToStock is true, then applies
// each row's own substitute-SKU decrement independently.
func (a *OrderChangeApplier) replaySubstituteGroup(ctx context.Context, step OrderChangeStep, source, salesOrderID, warehouseID string, li omsDomain.SalesOrderLineItem, changes []omsDomain.StagedChange, resolutions map[string]StockShortfallResolution, handledScanIDs map[string]bool, marker changeMarker) error {
	var group []omsDomain.StagedChange
	for _, s := range changes {
		if s.Action == omsDomain.ChangeSubstitute && s.ReplayedAt == nil && derefOrEmpty(s.LineItemID) == li.ID {
			group = append(group, s)
		}
	}

	var reverseQty int64
	for _, s := range group {
		if s.ReturnToStock {
			reverseQty += derefInt64(s.OriginalQtyCovered)
		}
	}
	if li.SKUID != nil && reverseQty > 0 {
		if err := a.reverseOriginalStock(ctx, source, warehouseID, li, reverseQty, group[0].ScannedAt); err != nil {
			return err
		}
	}

	for _, s := range group {
		if resolutions[s.ID] != StockShortfallWithoutItem {
			movements, err := a.recordMovement.Execute(ctx, invapp.AllocateSaleStockInput{
				SKUID: s.SKUID, WarehouseID: warehouseID, Type: invDomain.MovementTypeSale,
				Quantity: s.Quantity, Reason: fmt.Sprintf("%s substitute", source), OccurredAt: s.ScannedAt,
				ReconcileShortfall: resolutions[s.ID] == StockShortfallWithItem,
			})
			if err != nil {
				return err
			}
			for _, m := range movements {
				if err := linkLineItemMovement(ctx, a.db, a.linkRepo, li.ID, m); err != nil {
					return err
				}
			}
			if err := freezeCostAtSale(ctx, a.db, a.lineItemRepo, a.skuRepo, li.ID, s.SKUID, s.Quantity); err != nil {
				return err
			}
		}
		if err := a.markSubstituted(ctx, marker, step, salesOrderID, li.ID, s, resolutions[s.ID] == StockShortfallWithoutItem); err != nil {
			return err
		}
		handledScanIDs[s.ID] = true
	}
	return nil
}

// reverseOriginalStock adds qty back to the original line's SKU, walking
// its existing decrement movements batch-by-batch (same shape as
// restockLineItems) and reversing only up to qty in total -- a partial
// reversal primitive, unlike the old whole-line-only version, since not
// every Substitute row covering this line necessarily opts into
// ReturnToStock.
func (a *OrderChangeApplier) reverseOriginalStock(ctx context.Context, source, warehouseID string, li omsDomain.SalesOrderLineItem, qty int64, occurredAt time.Time) error {
	links, err := listLineItemMovements(ctx, a.db, a.linkRepo, li.ID)
	if err != nil {
		return err
	}
	remaining := qty
	for _, l := range links {
		if remaining <= 0 {
			break
		}
		if l.QuantityDelta >= 0 {
			continue
		}
		take := -l.QuantityDelta
		if take > remaining {
			take = remaining
		}
		if _, err := a.reverseMovement.Execute(ctx, invapp.RecordStockMovementInput{
			SKUID: *li.SKUID, WarehouseID: warehouseID, BatchID: l.BatchID, Type: invDomain.MovementTypeAdjustment,
			QuantityDelta: take, Reason: fmt.Sprintf("%s substitute", source), OccurredAt: occurredAt,
		}); err != nil {
			return err
		}
		remaining -= take
	}
	return nil
}

// refundTotal is replayRefund's running in-memory accumulator for one line
// item across however many Refund scans land on it within a single replay
// call -- see replay's refundTotals doc.
type refundTotal struct {
	Quantity         int64
	AmountMinorUnits int64
}

// replayRefund applies one refund change: the line item's refunded totals
// accumulate and the change becomes one SalesOrderRefund (#295), in one
// transaction. Nothing is sent from here: a refund whose order has a
// route (refundRouting) the shop sends automatically is pending, and the
// refund_dispatch job asks that route to pay it back afterwards, outside
// any transaction (RefundDispatcher); any other is by hand (its route
// remembered), and the order is flagged for a manual refund. Finishing
// picking or packing never waits for a channel or fails because of it.
//
// The refund is keyed by the change, so a change already recorded (a
// retry after its effect committed but before it was marked applied)
// changes nothing a second time.
//
// share is the change's part of the session's settlement (#335): the
// line gives back its goods, the customer is paid back what is left once
// the items added with a price came off -- nothing at all when they cost
// as much or more, so the refund is settled and never sent.
func (a *OrderChangeApplier) replayRefund(ctx context.Context, order *omsDomain.SalesOrder, li omsDomain.SalesOrderLineItem, s omsDomain.StagedChange, share omsDomain.RefundShare, totals map[string]refundTotal, marker changeMarker) error {
	amount := share.GoodsMinor
	route := ""
	if a.refundRoutes != nil {
		var err error
		if route, err = a.refundRoutes.RouteKeyFor(ctx, *order); err != nil {
			return fmt.Errorf("replayRefund: %w", err)
		}
	}

	total, ok := totals[li.ID]
	if !ok {
		total = refundTotal{Quantity: li.RefundedQuantity, AmountMinorUnits: li.RefundedAmountMinorUnits}
	}
	total.Quantity += s.Quantity
	total.AmountMinorUnits += amount

	applied := false
	err := tenant.WithTenant(ctx, a.db, func(ctx context.Context) error {
		created, state, err := a.recordRefund(ctx, order, li, s, share, route)
		if err != nil || !created {
			return err
		}
		applied = true
		if err := a.lineItemRepo.Update(ctx, li.ID, map[string]any{
			"refunded_quantity": total.Quantity, "refunded_amount_minor_units": total.AmountMinorUnits,
		}); err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, a.outboxRepo, events.SalesOrderLineItemUpdated, li.ID,
			eventrecord.Data{"sales_order_id": order.ID, "reason": OrderChangeReasonRefundIssued}, eventrecord.NewChanges().
				Set("refunded_quantity", total.Quantity-s.Quantity, total.Quantity).
				Set("refunded_amount_minor_units", total.AmountMinorUnits-amount, total.AmountMinorUnits)); err != nil {
			return err
		}
		if state != omsDomain.DispatchByHand {
			return nil
		}
		return flagOrderForRefundReview(ctx, a.salesOrderRepo, a.outboxRepo, order, li.ID, s.SKUID, s.Quantity, share.PayMinor)
	})
	if err != nil {
		return err
	}
	if applied {
		totals[li.ID] = total
	}
	return a.markApplied(ctx, marker, s.ID)
}

// recordRefund stores the change's SalesOrderRefund and raises
// oms.sales_order_refund.created -- created is false when the change has
// one already. Where it starts (pending or by hand, and why by hand) is
// read in this transaction (RefundRouting.StartDispatch: the shop's
// switch for its route, or the route's own policy per order).
func (a *OrderChangeApplier) recordRefund(ctx context.Context, order *omsDomain.SalesOrder, li omsDomain.SalesOrderLineItem, s omsDomain.StagedChange, share omsDomain.RefundShare, route string) (bool, omsDomain.DispatchState, error) {
	lineItemID, changeID := li.ID, s.ID
	refund := omsDomain.SalesOrderRefund{
		TenantID: tenant.IDFromContext(ctx), SalesOrderID: order.ID, LineItemID: &lineItemID, ItemName: li.Name,
		Quantity: s.Quantity, AmountMinorUnits: share.PayMinor, GoodsMinorUnits: share.GoodsMinor, CurrencyCode: order.CurrencyCode,
		State: omsDomain.RefundStateOpen, Reason: s.Reason, SourceChangeID: &changeID, Route: route,
	}
	if share.PayMinor <= 0 && share.GoodsMinor > 0 {
		// The items added with a price paid it: nothing to send.
		paidOn := s.ScannedAt
		refund.State, refund.PaidOn, refund.DispatchState = omsDomain.RefundStatePaid, &paidOn, omsDomain.DispatchSettled
	} else {
		start, err := a.refundRoutes.StartDispatch(ctx, *order, route)
		if err != nil {
			return false, "", fmt.Errorf("recordRefund: %w", err)
		}
		refund.DispatchState = start.State
		refund.SetLastError(start.Note)
	}
	created, err := a.refundRepo.Create(ctx, &refund)
	if err != nil || !created {
		return created, refund.DispatchState, err
	}
	return true, refund.DispatchState, eventrecord.Record(ctx, a.outboxRepo, events.SalesOrderRefundCreated, refund.ID, eventrecord.Data{
		"sales_order_id": order.ID, "line_item_id": li.ID, "quantity": s.Quantity, "amount_minor_units": share.PayMinor, "goods_minor_units": share.GoodsMinor,
		"currency_code": order.CurrencyCode, "state": string(refund.State), "dispatch_state": string(refund.DispatchState),
		"route": route, "reason": s.Reason, "source_change_id": s.ID, "reference": refund.Reference, "by_hand_reason": refund.LastError,
	})
}

// markApplied persists that a row's effect already committed -- its own
// transaction, separate from the effect itself (tenant.WithTenant must
// never nest), so this is the one small window a crash can still land in:
// see replay's doc comment.
func (a *OrderChangeApplier) markShippedWithout(ctx context.Context, marker changeMarker, id string) error {
	return tenant.WithTenant(ctx, a.db, func(ctx context.Context) error {
		return marker.MarkShippedWithout(ctx, id, time.Now())
	})
}

func (a *OrderChangeApplier) markApplied(ctx context.Context, marker changeMarker, id string) error {
	return tenant.WithTenant(ctx, a.db, func(ctx context.Context) error {
		return marker.MarkReplayed(ctx, id, time.Now())
	})
}

// markSubstituted marks one substitute change applied and records it, in
// one transaction. shippedWithout: staff chose to ship without the
// substitute -- the line was given up, nothing replaced it.
func (a *OrderChangeApplier) markSubstituted(ctx context.Context, marker changeMarker, step OrderChangeStep, salesOrderID, lineItemID string, s omsDomain.StagedChange, shippedWithout bool) error {
	return tenant.WithTenant(ctx, a.db, func(ctx context.Context) error {
		mark := marker.MarkReplayed
		if shippedWithout {
			mark = marker.MarkShippedWithout
		}
		if err := mark(ctx, s.ID, time.Now()); err != nil {
			return err
		}
		return eventrecord.Record(ctx, a.outboxRepo, events.SalesOrderLineItemSubstituted, lineItemID, eventrecord.Data{
			"sales_order_id": salesOrderID, "substitute_sku_id": s.SKUID, "quantity": s.Quantity,
			"original_qty_covered": derefInt64(s.OriginalQtyCovered), "return_to_stock": s.ReturnToStock, "source": string(step),
			"shipped_without": shippedWithout,
		})
	})
}
