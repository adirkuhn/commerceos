package posting

import (
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// StockDay is one day's stock movements: their value posts as one entry
// per day. Its source id is the day written as a UUID (DayID).
const StockDay SourceType = "stock_day"

// ErrNotADay: a stock day's id does not name a day.
var ErrNotADay = errs.New("POSTING_NOT_A_DAY", "not a stock day")

const dayIDSuffix = "-0000-0000-0000-000000000000"

// DayID is the source id of a day's stock entry: the date's digits as the
// first group of a UUID, so it fits the journal's source id and sorts by
// date.
func DayID(d time.Time) string { return d.UTC().Format("20060102") + dayIDSuffix }

// DayFromID reads the day back from DayID.
func DayFromID(id string) (time.Time, error) {
	if len(id) != 8+len(dayIDSuffix) || !strings.HasSuffix(id, dayIDSuffix) {
		return time.Time{}, ErrNotADay
	}
	d, err := time.Parse("20060102", id[:8])
	if err != nil {
		return time.Time{}, ErrNotADay
	}
	return d, nil
}

// StockAccounts are the ledger accounts of the stock roles.
type StockAccounts struct {
	Stock, GoodsReceived, CostOfSales, StockDifferences, PriceDifferences string
}

// Complete reports whether every stock role has an account.
func (a StockAccounts) Complete() bool {
	return a.Stock != "" && a.GoodsReceived != "" && a.CostOfSales != "" && a.StockDifferences != "" && a.PriceDifferences != ""
}

// StockAccountsFrom picks the stock role accounts out of a chart; roles
// without one stay "".
func StockAccountsFrom(chart []ledger.Account) StockAccounts {
	var out StockAccounts
	for _, a := range chart {
		switch a.Role {
		case ledger.RoleStock:
			out.Stock = a.ID
		case ledger.RoleGoodsReceived:
			out.GoodsReceived = a.ID
		case ledger.RoleCostOfSales:
			out.CostOfSales = a.ID
		case ledger.RoleStockDifferences:
			out.StockDifferences = a.ID
		case ledger.RolePriceDifferences:
			out.PriceDifferences = a.ID
		}
	}
	return out
}

// MovementKind is how a stock movement counts in the books.
type MovementKind string

const (
	// MovedSold: goods left for a sale; their cost is the cost of sales.
	MovedSold MovementKind = "sold"
	// MovedRestocked: goods of a sale came back; the cost of sales is
	// taken back at what the sale cost.
	MovedRestocked MovementKind = "restocked"
	// MovedReceived: goods received on a purchase order; the invoice is
	// still to come.
	MovedReceived MovementKind = "received"
	// MovedOther: any other change -- a write-off, a count, a receipt
	// without a purchase order.
	MovedOther MovementKind = "other"
)

// Movement is a stock movement with its value: positive when stock
// grows, negative when it shrinks. Known is false when the goods have no
// cost price: such a movement cannot be valued and posts nothing.
type Movement struct {
	Kind  MovementKind
	Value int64
	Known bool
}

// ForStockDay: the stock account takes the day's change in stock value;
// the other side is the cost of sales for sales and restocks, goods
// received (invoice to come) for purchase order receipts and stock
// differences for the rest. Nil when nothing of value moved.
func ForStockDay(day time.Time, moves []Movement, acc StockAccounts, language string) (*Plan, error) {
	var stock, sold, received, other int64
	for _, m := range moves {
		if !m.Known || m.Value == 0 {
			continue
		}
		stock += m.Value
		switch m.Kind {
		case MovedSold, MovedRestocked:
			sold -= m.Value
		case MovedReceived:
			received -= m.Value
		default:
			other -= m.Value
		}
	}
	if stock == 0 && sold == 0 && received == 0 && other == 0 {
		return nil, nil
	}
	if !acc.Complete() {
		return nil, ErrRoleMissing
	}
	lines := []journal.Line{
		{AccountID: acc.Stock, AmountMinor: stock},
		{AccountID: acc.CostOfSales, AmountMinor: sold},
		{AccountID: acc.GoodsReceived, AmountMinor: received},
		{AccountID: acc.StockDifferences, AmountMinor: other},
	}
	return finish(day, stockDayText(day, language), lines), nil
}

func stockDayText(day time.Time, language string) string {
	d := day.Format("02-01-2006")
	switch language {
	case "nl":
		return fmt.Sprintf("Voorraadmutaties %s", d)
	case "pt-BR":
		return fmt.Sprintf("Movimentos de estoque %s", d)
	}
	return fmt.Sprintf("Stock movements %s", d)
}

// Receipt is what a purchase invoice's goods were received at, when the
// invoice belongs to a purchase order and the shop keeps stock in the
// books.
type Receipt struct {
	// Value is the value the goods were received at (posted to goods
	// received, invoice to come).
	Value int64
	// AtInvoice clears goods received at the invoiced net instead, with no
	// price difference: for an order invoiced in parts, where what each
	// part received cannot be told apart.
	AtInvoice bool
	// Goods are the ledger accounts whose lines are the goods themselves:
	// the stock and cost of sales accounts. Lines without a category count
	// as goods too.
	Goods map[string]bool
}

// DeliveryReceipt is how an invoice linked to one delivery of a purchase
// order clears goods received: the first invoice for that delivery clears
// what the delivery was received at; a later invoice for the same delivery
// finds nothing left to clear, so its goods are a price difference.
func DeliveryReceipt(received int64, first bool, goods map[string]bool) *Receipt {
	if !first {
		received = 0
	}
	return &Receipt{Value: received, Goods: goods}
}

// clearReceipt moves a purchase invoice's goods lines to goods received
// (keeping their VAT codes, which the VAT return counts as the base), then
// corrects goods received to what the goods came in at: the rest of their
// net is a price difference.
func clearReceipt(lines []journal.Line, r *Receipt, suspense string, acc StockAccounts) ([]journal.Line, error) {
	if !acc.Complete() {
		return nil, ErrRoleMissing
	}
	var goods int64
	out := make([]journal.Line, 0, len(lines)+2)
	for _, l := range lines {
		if l.AccountID == suspense || r.Goods[l.AccountID] {
			goods += l.AmountMinor
			l.AccountID = acc.GoodsReceived
		}
		out = append(out, l)
	}
	value := r.Value
	if r.AtInvoice {
		value = goods
	}
	out = append(out,
		journal.Line{AccountID: acc.GoodsReceived, AmountMinor: value - goods},
		journal.Line{AccountID: acc.PriceDifferences, AmountMinor: goods - value})
	return out, nil
}
