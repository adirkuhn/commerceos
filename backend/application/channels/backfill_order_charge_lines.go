package channels

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// BackfillOrderChargeLinesBatchSize is how many orders one call lines. A
// WooCommerce order with fees is read again from Woo (an API round trip),
// so a call stays well inside a request's time budget; the caller repeats
// with NextCursor until it comes back empty.
const BackfillOrderChargeLinesBatchSize = 25

// backfillTolerance is how far, in minor units, an order's lines may add
// up off its total before the backfill reports it: cent rounding.
const backfillTolerance = 2

type BackfillOrderChargeLinesInput struct {
	// Cursor is the previous call's NextCursor; empty starts at the first
	// order.
	Cursor string
}

type BackfillOrderChargeLinesResult struct {
	// Processed is how many orders were looked at; LinesCreated how many
	// charge lines were made for them.
	Processed    int
	LinesCreated int
	// OffTotal names each order (by number) whose lines and their VAT now
	// add up to more than backfillTolerance off its total.
	OffTotal []string
	// Errors names each order that could not be lined; one failure never
	// stops the rest of the batch.
	Errors []string
	// NextCursor is empty once there is nothing left to look at.
	NextCursor string
}

// BackfillOrderChargeLinesUseCase gives the orders saved before shipping
// and fees became lines their charge lines (one tenant, the caller's).
// It only writes orders, never invoices, and skips an order that already
// has a charge line, so it can run again.
//
//   - A WooCommerce order with fees (kept, or seen in a total holding more
//     than its goods, VAT and shipping) is read again from Woo: a line per
//     shipping line and fee, coded by the tax Woo charged, as the import
//     does. Its fee columns are set from them.
//   - Any other order's shipping and fee columns become lines carrying
//     the order's VAT beyond its goods (oms.LegacyChargesOf), coded by the
//     rate charged.
//   - Shipping or a fee charged at 0% beside taxed goods follows the
//     goods' VAT out of its amount: the order's total stays, its VAT
//     (sales_orders.tax_total_minor_units) grows by that VAT.
type BackfillOrderChargeLinesUseCase struct {
	db       *gorm.DB
	unlined  omsDomain.UnlinedChargesLister
	orders   omsDomain.SalesOrderRepository
	lines    omsDomain.SalesOrderLineItemRepository
	origins  orderOriginReader
	clients  wooClientResolver
	vatCodes lineVATCodes
	outbox   eventrecord.Enqueuer
	now      func() time.Time
}

func NewBackfillOrderChargeLinesUseCase(db *gorm.DB, unlined omsDomain.UnlinedChargesLister, orders omsDomain.SalesOrderRepository, lines omsDomain.SalesOrderLineItemRepository, origins orderOriginReader, clients wooClientResolver, vatCodes lineVATCodes, outbox eventrecord.Enqueuer) *BackfillOrderChargeLinesUseCase {
	return &BackfillOrderChargeLinesUseCase{db: db, unlined: unlined, orders: orders, lines: lines, origins: origins, clients: clients, vatCodes: vatCodes, outbox: outbox, now: time.Now}
}

// unlinedOrder is an order of the batch with what lining it needs.
type unlinedOrder struct {
	order  omsDomain.SalesOrder
	goods  []omsDomain.SalesOrderLineItem
	origin *integrationsDomain.SalesOrderOrigin
}

// refetch: a Woo order whose fees are kept or show in its total.
func (u unlinedOrder) refetch() bool {
	o := u.origin
	if o == nil || o.Origin != integrationsDomain.OriginWooCommerce || o.ConnectionID == nil || o.ExternalOrderID == "" {
		return false
	}
	fee := omsDomain.UnlinedFee(u.order, u.goods)
	return u.order.FeeTotalMinorUnits != 0 || fee > backfillTolerance || fee < -backfillTolerance
}

func (uc *BackfillOrderChargeLinesUseCase) Execute(ctx context.Context, in BackfillOrderChargeLinesInput) (*BackfillOrderChargeLinesResult, error) {
	batch, err := uc.read(ctx, in.Cursor)
	if err != nil {
		return nil, fmt.Errorf("backfillOrderChargeLines: %w", err)
	}
	result := &BackfillOrderChargeLinesResult{}
	clients := map[string]integrationsDomain.WooClient{}
	for _, u := range batch {
		result.Processed++
		var woo *integrationsDomain.WooOrder
		if u.refetch() {
			if woo, err = refetchWooOrder(ctx, uc.clients, clients, *u.origin); err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("order %s: %v", u.order.Number, err))
				continue
			}
		}
		created, off, err := uc.line(ctx, u.order.ID, woo)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("order %s: %v", u.order.Number, err))
			continue
		}
		result.LinesCreated += created
		if off {
			result.OffTotal = append(result.OffTotal, u.order.Number)
		}
	}
	if len(batch) == BackfillOrderChargeLinesBatchSize {
		result.NextCursor = batch[len(batch)-1].order.ID
	}
	return result, nil
}

// read lists the batch with each order's goods and origin, in one
// transaction.
func (uc *BackfillOrderChargeLinesUseCase) read(ctx context.Context, cursor string) ([]unlinedOrder, error) {
	var out []unlinedOrder
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		orders, err := uc.unlined.ListUnlinedCharges(ctx, cursor, BackfillOrderChargeLinesBatchSize)
		if err != nil {
			return err
		}
		for _, o := range orders {
			goods, err := uc.lines.ListBySalesOrder(ctx, o.ID)
			if err != nil {
				return err
			}
			u := unlinedOrder{order: o, goods: goods}
			if u.origin, err = uc.origins.Of(ctx, o.ID); err != nil && !errors.Is(err, integrationsDomain.ErrSalesOrderOriginNotFound) {
				return err
			}
			out = append(out, u)
		}
		return nil
	})
	return out, err
}

// refetchWooOrder reads an order again from the shop it came from;
// clients keeps each connection's client for the rest of the batch.
func refetchWooOrder(ctx context.Context, resolver wooClientResolver, clients map[string]integrationsDomain.WooClient, origin integrationsDomain.SalesOrderOrigin) (*integrationsDomain.WooOrder, error) {
	client, ok := clients[*origin.ConnectionID]
	if !ok {
		var err error
		if client, err = resolver.ClientFor(ctx, *origin.ConnectionID); err != nil {
			return nil, err
		}
		clients[*origin.ConnectionID] = client
	}
	wo, err := client.GetOrder(ctx, origin.ExternalOrderID)
	if err != nil {
		return nil, fmt.Errorf("fetch woo order %s: %w", origin.ExternalOrderID, err)
	}
	return wo, nil
}

// line gives one order its charge lines in its own transaction, unless
// it got one meanwhile; off says its lines then miss its total.
func (uc *BackfillOrderChargeLinesUseCase) line(ctx context.Context, orderID string, woo *integrationsDomain.WooOrder) (created int, off bool, err error) {
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		order, err := uc.orders.FindByID(ctx, orderID)
		if err != nil {
			return err
		}
		all, err := uc.lines.ListAllBySalesOrder(ctx, orderID)
		if err != nil {
			return err
		}
		goods, existing := omsDomain.SplitLines(all)
		if len(existing) > 0 {
			return nil
		}
		provider := ""
		if woo != nil {
			provider = string(integrationsDomain.ProviderWooCommerce)
		}
		vatCodes, err := uc.vatCodes.ForOrder(ctx, provider)
		if err != nil {
			return err
		}
		before := *order
		var charges []omsDomain.SalesOrderLineItem
		var addedTax int64
		fields := map[string]any{}
		if woo != nil {
			wc := wooCharges(*woo)
			charges, addedTax = wooChargeLineItems(vatCodes, order.TenantID, goods, wc, uc.now())
			ct := wooChargeTotals(wc)
			fields["shipping_total_minor_units"], fields["fee_label"], fields["fee_total_minor_units"] = ct.ShippingMinorUnits, ct.FeeLabel, ct.FeeMinorUnits
			order.ShippingTotalMinorUnits, order.FeeLabel, order.FeeTotalMinorUnits = ct.ShippingMinorUnits, ct.FeeLabel, ct.FeeMinorUnits
		} else {
			charges, addedTax = legacyChargeLineItems(vatCodes, *order, goods, uc.now())
		}
		if addedTax != 0 {
			order.TaxTotalMinorUnits += addedTax
			fields["tax_total_minor_units"] = order.TaxTotalMinorUnits
		}
		for i := range charges {
			charges[i].SalesOrderID = orderID
			if err := uc.lines.Create(ctx, &charges[i]); err != nil {
				return err
			}
		}
		if len(fields) > 0 {
			fields["updated_at"] = uc.now()
			if err := uc.orders.Update(ctx, orderID, fields); err != nil {
				return err
			}
		}
		if err := vatCodes.Done(ctx, orderID); err != nil {
			return err
		}
		if len(charges) > 0 {
			changes := eventrecord.NewChanges().
				Set("tax_total_minor_units", before.TaxTotalMinorUnits, order.TaxTotalMinorUnits).
				Set("shipping_total_minor_units", before.ShippingTotalMinorUnits, order.ShippingTotalMinorUnits).
				Set("fee_label", before.FeeLabel, order.FeeLabel).
				Set("fee_total_minor_units", before.FeeTotalMinorUnits, order.FeeTotalMinorUnits)
			if err := eventrecord.Record(ctx, uc.outbox, events.SalesOrderChargesLined, orderID, changes,
				eventrecord.Data{"line_count": len(charges), "refetched": woo != nil}); err != nil {
				return err
			}
		}
		created = len(charges)
		off = linesOffTotal(*order, goods, charges)
		return nil
	})
	return created, off, err
}

// legacyChargeLineItems are an order's charge lines from its old columns
// (oms.LegacyChargesOf), coded by the rate charged; one charged at 0%
// beside taxed goods follows the goods' VAT out of its amount, and
// addedTax is the VAT that adds to the order.
func legacyChargeLineItems(vatCodes *apptax.OrderCodes, order omsDomain.SalesOrder, goods []omsDomain.SalesOrderLineItem, now time.Time) (lines []omsDomain.SalesOrderLineItem, addedTax int64) {
	for _, c := range omsDomain.LegacyChargesOf(order, goods) {
		line := omsDomain.SalesOrderLineItem{
			TenantID: order.TenantID, Kind: c.Kind, Name: c.Name, Quantity: 1, StockStatus: omsDomain.StockStatusDecremented, CreatedAt: now,
		}
		if c.AtGoodsVAT {
			shares, tax := goodsVATLines(vatCodes, line, goods, c.Amount)
			lines = append(lines, shares...)
			addedTax += tax
			continue
		}
		net := c.Amount
		if c.Inclusive {
			net -= c.Tax
		}
		line.PriceMinorUnits, line.SubtotalMinorUnits, line.SubtotalTaxMinorUnits = c.Amount, c.Amount, c.Tax
		line.TotalMinorUnits, line.TotalTaxMinorUnits, line.TotalIncludesTax = c.Amount, c.Tax, c.Inclusive
		line.VATCodeID = vatCodes.Pick(vat.SoldLine{Net: net, Tax: c.Tax, Quantity: 1, TaxKnown: true})
		lines = append(lines, line)
	}
	return lines, addedTax
}

// linesOffTotal says whether an order's lines with their VAT add up to
// more than cent rounding off its total.
func linesOffTotal(order omsDomain.SalesOrder, goods, charges []omsDomain.SalesOrderLineItem) bool {
	d := lineGap(order, goods, charges)
	return d > backfillTolerance || d < -backfillTolerance
}

// lineGap is what an order's total holds beyond its lines with their VAT.
func lineGap(order omsDomain.SalesOrder, lines ...[]omsDomain.SalesOrderLineItem) int64 {
	gap := order.TotalMinorUnits
	for _, ls := range lines {
		for _, l := range ls {
			gap -= l.TotalInclTax()
		}
	}
	return gap
}
