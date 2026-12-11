package channels

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// BackfillOrderMissingLinesBatchSize is how many orders one call repairs:
// each is read again from Woo (an API round trip), so a call stays well
// inside a request's time budget.
const BackfillOrderMissingLinesBatchSize = 25

// OffTotalReason says why an order's lines still do not add up to its
// total after the missing-line backfill looked at it.
type OffTotalReason string

const (
	// OffTotalOrderOpen: it is still to be shipped, so a line added now
	// would be picked without its stock being taken.
	OffTotalOrderOpen OffTotalReason = "order_open"
	// OffTotalTotalDiffers: Woo has another total for it.
	OffTotalTotalDiffers OffTotalReason = "total_differs"
	// OffTotalLinesChanged: it has a product line Woo does not have.
	OffTotalLinesChanged OffTotalReason = "lines_changed"
	// OffTotalUnexplained: Woo's own lines do not make up the difference.
	OffTotalUnexplained OffTotalReason = "unexplained"
)

// StillOffTotal is an order the backfill could not make add up.
type StillOffTotal struct {
	Number string
	Reason OffTotalReason
	// OffByMinorUnits is what its total holds beyond its lines (negative:
	// the lines come to more).
	OffByMinorUnits int64
}

type BackfillOrderMissingLinesInput struct {
	// Cursor is the previous call's NextCursor; empty starts at the first
	// order.
	Cursor string
}

type BackfillOrderMissingLinesResult struct {
	// Processed is how many orders were looked at.
	Processed int
	// LinesCreated is how many lines were added, UnlinkedLines how many of
	// them match no product of the catalog.
	LinesCreated  int
	UnlinkedLines int
	StillOff      []StillOffTotal
	// Errors names each order that could not be read or written; one
	// failure never stops the rest of the batch.
	Errors []string
	// NextCursor is empty once there is nothing left to look at.
	NextCursor string
}

// BackfillOrderMissingLinesUseCase adds the product lines the first
// WooCommerce import dropped (an item without a SKU, or with one the
// catalog did not have) to the orders whose lines do not add up to their
// total (one tenant, the caller's). Each is read again from Woo and gets
// the lines it lacks, linked and coded as the import does.
//
// The order's total never changes and no stock moves: the sale was long
// ago, and the new lines owe none. An order still to be shipped, or one
// whose total or lines Woo no longer agrees on, is left alone and
// reported. An unlinked line does not put its order up for SKU review:
// these are old sales, not work to do. It can run again: an order that
// adds up is not looked at.
type BackfillOrderMissingLinesUseCase struct {
	db       *gorm.DB
	offTotal omsDomain.OffTotalOrders
	orders   omsDomain.SalesOrderRepository
	lines    omsDomain.SalesOrderLineItemRepository
	skus     wooLineSKUs
	origins  orderOriginReader
	clients  wooClientResolver
	vatCodes lineVATCodes
	outbox   eventrecord.Enqueuer
	now      func() time.Time
}

func NewBackfillOrderMissingLinesUseCase(db *gorm.DB, offTotal omsDomain.OffTotalOrders, orders omsDomain.SalesOrderRepository, lines omsDomain.SalesOrderLineItemRepository, skus wooLineSKUs, origins orderOriginReader, clients wooClientResolver, vatCodes lineVATCodes, outbox eventrecord.Enqueuer) *BackfillOrderMissingLinesUseCase {
	return &BackfillOrderMissingLinesUseCase{db: db, offTotal: offTotal, orders: orders, lines: lines, skus: skus, origins: origins, clients: clients, vatCodes: vatCodes, outbox: outbox, now: time.Now}
}

func (uc *BackfillOrderMissingLinesUseCase) Execute(ctx context.Context, in BackfillOrderMissingLinesInput) (*BackfillOrderMissingLinesResult, error) {
	type offOrder struct {
		order  omsDomain.SalesOrder
		origin integrationsDomain.SalesOrderOrigin
	}
	var batch []offOrder
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		orders, err := uc.offTotal.ListOffTotal(ctx, in.Cursor, backfillTolerance, BackfillOrderMissingLinesBatchSize)
		if err != nil {
			return err
		}
		for _, o := range orders {
			origin, err := uc.origins.Of(ctx, o.ID)
			if err != nil {
				return err
			}
			batch = append(batch, offOrder{order: o, origin: *origin})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("backfillOrderMissingLines: %w", err)
	}
	result := &BackfillOrderMissingLinesResult{}
	clients := map[string]integrationsDomain.WooClient{}
	for _, b := range batch {
		result.Processed++
		wo, err := refetchWooOrder(ctx, uc.clients, clients, b.origin)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("order %s: %v", b.order.Number, err))
			continue
		}
		repaired, err := uc.repair(ctx, b.order.ID, *wo)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("order %s: %v", b.order.Number, err))
			continue
		}
		result.LinesCreated += repaired.created
		result.UnlinkedLines += repaired.unlinked
		if repaired.reason != "" {
			result.StillOff = append(result.StillOff, StillOffTotal{Number: b.order.Number, Reason: repaired.reason, OffByMinorUnits: repaired.gap})
		}
	}
	if len(batch) == BackfillOrderMissingLinesBatchSize {
		result.NextCursor = batch[len(batch)-1].order.ID
	}
	return result, nil
}

// repairedOrder is what repair did: reason is empty once the order adds
// up, else gap is what it is still off.
type repairedOrder struct {
	created, unlinked int
	reason            OffTotalReason
	gap               int64
}

// repair adds the lines wo has and the order lacks, in one transaction
// that holds the order: a second run waits and then finds it adds up.
func (uc *BackfillOrderMissingLinesUseCase) repair(ctx context.Context, orderID string, wo integrationsDomain.WooOrder) (repairedOrder, error) {
	var out repairedOrder
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.offTotal.Lock(ctx, orderID); err != nil {
			return err
		}
		order, err := uc.orders.FindByID(ctx, orderID)
		if err != nil {
			return err
		}
		all, err := uc.lines.ListAllBySalesOrder(ctx, orderID)
		if err != nil {
			return err
		}
		goods, charges := omsDomain.SplitLines(all)
		gap := lineGap(*order, all)
		if addsUp(gap) {
			return nil
		}
		missing, reason := linesToAdd(*order, goods, wo)
		if reason != "" {
			out = repairedOrder{reason: reason, gap: gap}
			return nil
		}
		vatCodes, err := uc.vatCodes.ForOrder(ctx, string(integrationsDomain.ProviderWooCommerce))
		if err != nil {
			return err
		}
		var added []omsDomain.SalesOrderLineItem
		unlinked := 0
		for _, li := range missing {
			sku, err := resolveWooLineSKU(ctx, uc.skus, li.SKU, li.Name)
			if err != nil {
				return err
			}
			if sku == nil {
				unlinked++
			}
			line := wooGoodsLine(vatCodes, li, sku)
			line.TenantID, line.SalesOrderID, line.CreatedAt = order.TenantID, orderID, uc.now()
			added = append(added, line)
		}
		left := lineGap(*order, all, added)
		if abs(left) >= abs(gap) {
			out = repairedOrder{reason: OffTotalUnexplained, gap: gap}
			return nil
		}
		for i := range added {
			if err := uc.lines.Create(ctx, &added[i]); err != nil {
				return err
			}
		}
		addedTax, err := uc.taxShipping(ctx, vatCodes, goods, added, charges)
		if err != nil {
			return err
		}
		changes := eventrecord.NewChanges().Set("tax_total_minor_units", order.TaxTotalMinorUnits, order.TaxTotalMinorUnits+addedTax)
		if addedTax != 0 {
			if err := uc.orders.Update(ctx, orderID, map[string]any{"tax_total_minor_units": order.TaxTotalMinorUnits + addedTax, "updated_at": uc.now()}); err != nil {
				return err
			}
		}
		if err := vatCodes.Done(ctx, orderID); err != nil {
			return err
		}
		out = repairedOrder{created: len(added), unlinked: unlinked}
		if !addsUp(left) {
			out.reason, out.gap = OffTotalUnexplained, left
		}
		return eventrecord.Record(ctx, uc.outbox, events.SalesOrderMissingLinesAdded, orderID, changes,
			eventrecord.Data{"line_count": len(added), "unlinked_line_count": unlinked})
	})
	if err != nil {
		return repairedOrder{}, err
	}
	return out, nil
}

// linesToAdd are the Woo lines an order lacks, or why it is left alone.
func linesToAdd(order omsDomain.SalesOrder, goods []omsDomain.SalesOrderLineItem, wo integrationsDomain.WooOrder) ([]integrationsDomain.WooOrderLineItem, OffTotalReason) {
	done := order.Status == omsDomain.SalesOrderStatusShipped || order.Status == omsDomain.SalesOrderStatusCompleted
	if order.Status.ReducesStock() && !done {
		return nil, OffTotalOrderOpen
	}
	if total, _ := ParseWooPriceToMinorUnits(wo.Total); total != order.TotalMinorUnits {
		return nil, OffTotalTotalDiffers
	}
	missing, extra := missingWooLines(goods, wo.LineItems)
	switch {
	case extra:
		return nil, OffTotalLinesChanged
	case len(missing) == 0:
		return nil, OffTotalUnexplained
	}
	return missing, ""
}

// taxShipping has the shipping of an order whose goods had no VAT until
// taxed ones were added follow their VAT when it was charged at 0%, as the
// import does (see wooChargeLineItems). It returns the VAT that adds to
// the order. With goods taxed before, its shipping was settled already.
func (uc *BackfillOrderMissingLinesUseCase) taxShipping(ctx context.Context, vatCodes *apptax.OrderCodes, before, added, charges []omsDomain.SalesOrderLineItem) (int64, error) {
	if goodsTaxed(before) || !goodsTaxed(added) {
		return 0, nil
	}
	goods := append(append([]omsDomain.SalesOrderLineItem{}, before...), added...)
	var addedTax int64
	for _, c := range charges {
		if c.Kind != omsDomain.LineKindShipping || !wooChargeFollowsGoods(vatCodes, wooCharge{Net: c.TotalMinorUnits, Tax: c.TotalTaxMinorUnits}, nil) {
			continue
		}
		shares, tax := goodsVATLines(vatCodes, c, goods, c.TotalMinorUnits)
		addedTax += tax
		for i, l := range shares {
			if i > 0 {
				l.ID = ""
				if err := uc.lines.Create(ctx, &l); err != nil {
					return 0, err
				}
				continue
			}
			if err := uc.lines.Update(ctx, c.ID, map[string]any{
				"price_minor_units": l.PriceMinorUnits, "subtotal_minor_units": l.SubtotalMinorUnits, "subtotal_tax_minor_units": l.SubtotalTaxMinorUnits,
				"total_minor_units": l.TotalMinorUnits, "total_tax_minor_units": l.TotalTaxMinorUnits, "total_includes_tax": l.TotalIncludesTax,
				"vat_code_id": l.VATCodeID,
			}); err != nil {
				return 0, err
			}
		}
	}
	return addedTax, nil
}

// addsUp says whether a gap is no more than cent rounding.
func addsUp(gap int64) bool { return abs(gap) <= backfillTolerance }

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
