package oms

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SpreadPOSDiscountsBatchSize is how many orders one call looks at.
const SpreadPOSDiscountsBatchSize = 50

// orderTolerance is how far, in minor units, an order's lines may add up
// off its total and still be taken to add up (cent rounding).
const orderTolerance = 2

// ErrInvalidOrderCursor: a cursor that is not an order id.
var ErrInvalidOrderCursor = errs.New("ORDER_CURSOR_INVALID", "invalid order cursor")

// POSDiscountStatus is what the till-discount repair does, or did, with an
// order.
type POSDiscountStatus string

const (
	// POSDiscountRepairable: its discount would come off its lines.
	POSDiscountRepairable POSDiscountStatus = "repairable"
	// POSDiscountRepaired: its discount came off its lines.
	POSDiscountRepaired POSDiscountStatus = "repaired"
	// POSDiscountInvoiced: an invoice was made from it; left alone.
	POSDiscountInvoiced POSDiscountStatus = "invoiced"
	// POSDiscountPosted: its invoice is in the books; left alone.
	POSDiscountPosted POSDiscountStatus = "posted"
	// POSDiscountStillOff: spreading its discount would not make its
	// lines add up (something else is off); left alone.
	POSDiscountStillOff POSDiscountStatus = "still_off"
	// posDiscountAddsUp: its lines add up already; it is left out.
	posDiscountAddsUp POSDiscountStatus = ""
)

// DiscountSpreadLine is one line's amounts before and after the spread.
type DiscountSpreadLine struct {
	LineID, Name                  string
	TotalBefore, TotalAfter       int64
	TotalTaxBefore, TotalTaxAfter int64
	TotalIncludesTax              bool
}

// POSDiscountOrder is one order the repair looked at.
type POSDiscountOrder struct {
	OrderID, Number, CurrencyCode string
	Status                        POSDiscountStatus
	TotalMinorUnits               int64
	DiscountTotalMinorUnits       int64
	// LinesBefore / LinesAfter are its lines with their VAT before and
	// after the spread.
	LinesBefore, LinesAfter int64
	// Lines are the lines the spread changes (or changed).
	Lines []DiscountSpreadLine
}

type SpreadPOSDiscountsInput struct {
	// Cursor is the previous call's NextCursor; empty starts at the first
	// order.
	Cursor string
	// Apply writes the spread; without it nothing changes and the result
	// says what would.
	Apply bool
}

type SpreadPOSDiscountsResult struct {
	Applied   bool
	Processed int
	// Orders are the ones repaired, or that would be.
	Orders []POSDiscountOrder
	// Skipped are the ones left alone: invoiced, posted or still off.
	Skipped []POSDiscountOrder
	// Errors names each order that could not be written; one failure never
	// stops the rest of the batch.
	Errors []string
	// NextCursor is empty once there is nothing left to look at.
	NextCursor string
}

type posDiscountLines interface {
	ListAllBySalesOrders(ctx context.Context, salesOrderIDs []string) (map[string][]omsDomain.SalesOrderLineItem, error)
	Update(ctx context.Context, id string, fields map[string]any) error
}

type orderVATCodes interface {
	ForOrder(ctx context.Context, provider string) (*apptax.OrderCodes, error)
}

// SpreadPOSDiscountsUseCase takes the till discount older point-of-sale
// orders stored but never took off their lines off them now, with the
// rules a new sale follows (spreadOrderDiscount): in proportion to the
// lines' totals, their VAT worked out again at their code's rate. The
// order's total and VAT total stay, and no stock moves.
//
// It only lists what it would change unless asked to apply. An order an
// invoice was made from, or whose invoice is in the books, is left for
// the shop to decide on, as is one the spread would not make add up. It
// can run again: an order whose lines add up is not looked at.
type SpreadPOSDiscountsUseCase struct {
	db       *gorm.DB
	orders   omsDomain.UnspreadPOSDiscounts
	lines    posDiscountLines
	vatCodes orderVATCodes
	outbox   eventrecord.Enqueuer
}

func NewSpreadPOSDiscountsUseCase(db *gorm.DB, orders omsDomain.UnspreadPOSDiscounts, lines posDiscountLines, vatCodes orderVATCodes, outbox eventrecord.Enqueuer) *SpreadPOSDiscountsUseCase {
	return &SpreadPOSDiscountsUseCase{db: db, orders: orders, lines: lines, vatCodes: vatCodes, outbox: outbox}
}

func (uc *SpreadPOSDiscountsUseCase) Execute(ctx context.Context, in SpreadPOSDiscountsInput) (*SpreadPOSDiscountsResult, error) {
	if in.Cursor != "" {
		if _, err := uuid.Parse(in.Cursor); err != nil {
			return nil, ErrInvalidOrderCursor
		}
	}
	var batch []omsDomain.UnspreadPOSDiscount
	var lines map[string][]omsDomain.SalesOrderLineItem
	var codes *apptax.OrderCodes
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if batch, err = uc.orders.ListUnspreadPOSDiscounts(ctx, in.Cursor, orderTolerance, SpreadPOSDiscountsBatchSize); err != nil {
			return err
		}
		ids := make([]string, len(batch))
		for i, b := range batch {
			ids[i] = b.Order.ID
		}
		if lines, err = uc.lines.ListAllBySalesOrders(ctx, ids); err != nil {
			return err
		}
		codes, err = uc.vatCodes.ForOrder(ctx, "")
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("spreadPOSDiscounts: %w", err)
	}
	result := &SpreadPOSDiscountsResult{Applied: in.Apply}
	for _, b := range batch {
		result.Processed++
		o := planPOSDiscount(codes, b, lines[b.Order.ID])
		if o.Status == posDiscountAddsUp {
			continue // another run spread it after the batch was listed
		}
		// A still-off order is read again under its lock too: the batch's
		// reads may straddle another run's commit.
		if in.Apply && (o.Status == POSDiscountRepairable || o.Status == POSDiscountStillOff) {
			applied, err := uc.apply(ctx, b.Order.ID)
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("order %s: %v", b.Order.Number, err))
				continue
			}
			if applied == nil {
				continue // it adds up already: another run spread it
			}
			o = *applied
		}
		switch o.Status {
		case POSDiscountRepairable, POSDiscountRepaired:
			result.Orders = append(result.Orders, o)
		default:
			result.Skipped = append(result.Skipped, o)
		}
	}
	if len(batch) == SpreadPOSDiscountsBatchSize {
		result.NextCursor = batch[len(batch)-1].Order.ID
	}
	return result, nil
}

// apply spreads one order's discount in a transaction that holds it,
// reading it again first: a second run waits, then finds it adds up (nil).
func (uc *SpreadPOSDiscountsUseCase) apply(ctx context.Context, orderID string) (*POSDiscountOrder, error) {
	var out *POSDiscountOrder
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.orders.Lock(ctx, orderID); err != nil {
			return err
		}
		u, err := uc.orders.FindUnspreadPOSDiscount(ctx, orderID, orderTolerance)
		if err != nil || u == nil {
			return err
		}
		lines, err := uc.lines.ListAllBySalesOrders(ctx, []string{orderID})
		if err != nil {
			return err
		}
		codes, err := uc.vatCodes.ForOrder(ctx, "")
		if err != nil {
			return err
		}
		o := planPOSDiscount(codes, *u, lines[orderID])
		if o.Status == posDiscountAddsUp {
			return nil
		}
		out = &o
		if o.Status != POSDiscountRepairable {
			return nil
		}
		for _, l := range o.Lines {
			if err := uc.lines.Update(ctx, l.LineID, map[string]any{
				"total_minor_units": l.TotalAfter, "total_tax_minor_units": l.TotalTaxAfter,
			}); err != nil {
				return err
			}
			changes := eventrecord.NewChanges().
				Set("total_minor_units", l.TotalBefore, l.TotalAfter).
				Set("total_tax_minor_units", l.TotalTaxBefore, l.TotalTaxAfter)
			if err := eventrecord.Record(ctx, uc.outbox, events.SalesOrderLineItemUpdated, l.LineID, changes,
				eventrecord.Data{"sales_order_id": orderID, "reason": OrderChangeReasonDiscountSpread}); err != nil {
				return err
			}
		}
		out.Status = POSDiscountRepaired
		return eventrecord.Record(ctx, uc.outbox, events.SalesOrderDiscountSpread, orderID, eventrecord.Data{
			"line_count": len(o.Lines), "discount_total_minor_units": o.DiscountTotalMinorUnits,
			"lines_total_before_minor_units": o.LinesBefore, "lines_total_after_minor_units": o.LinesAfter,
		})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// planPOSDiscount works out what spreading an order's till discount over
// its goods does, as a new sale would (spreadOrderDiscount), and whether
// the order may be repaired: not when it was invoiced or posted, nor when
// its lines would still not add up to its total.
func planPOSDiscount(codes *apptax.OrderCodes, u omsDomain.UnspreadPOSDiscount, lines []omsDomain.SalesOrderLineItem) POSDiscountOrder {
	order := u.Order
	out := POSDiscountOrder{
		OrderID: order.ID, Number: order.Number, CurrencyCode: order.CurrencyCode,
		TotalMinorUnits: order.TotalMinorUnits, DiscountTotalMinorUnits: order.DiscountTotalMinorUnits,
	}
	goods, charges := omsDomain.SplitLines(lines)
	spread := append([]omsDomain.SalesOrderLineItem(nil), goods...)
	spreadOrderDiscount(codes, spread, order.DiscountTotalMinorUnits)
	for i, g := range goods {
		after := spread[i]
		out.LinesBefore += g.TotalInclTax()
		out.LinesAfter += after.TotalInclTax()
		if after.TotalMinorUnits != g.TotalMinorUnits || after.TotalTaxMinorUnits != g.TotalTaxMinorUnits {
			out.Lines = append(out.Lines, DiscountSpreadLine{
				LineID: g.ID, Name: g.Name, TotalIncludesTax: g.TotalIncludesTax,
				TotalBefore: g.TotalMinorUnits, TotalAfter: after.TotalMinorUnits,
				TotalTaxBefore: g.TotalTaxMinorUnits, TotalTaxAfter: after.TotalTaxMinorUnits,
			})
		}
	}
	for _, c := range charges {
		out.LinesBefore += c.TotalInclTax()
		out.LinesAfter += c.TotalInclTax()
	}
	gap, before := order.TotalMinorUnits-out.LinesAfter, order.TotalMinorUnits-out.LinesBefore
	switch {
	case before >= -orderTolerance && before <= orderTolerance:
		// Its lines add up already: another run spread its discount
		// after the batch was listed (each read sees what was committed
		// by then).
		out.Status = posDiscountAddsUp
	case u.Posted:
		out.Status = POSDiscountPosted
	case u.Invoiced:
		out.Status = POSDiscountInvoiced
	case len(out.Lines) == 0 || gap > orderTolerance || gap < -orderTolerance:
		out.Status = POSDiscountStillOff
	default:
		out.Status = POSDiscountRepairable
	}
	return out
}
