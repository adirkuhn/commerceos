// Package stockbooks is a shop keeping the value of its stock in the
// books: from a start date each day's stock movements post at their cost
// (cost of sales, goods received, write-offs and counts), and the stock
// valuation shows what the stock on hand is worth against what the stock
// account holds.
package stockbooks

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrFromLocked: the start date falls in a locked period, where its
	// movements could no longer post.
	ErrFromLocked = errs.New("STOCK_BOOKS_FROM_LOCKED", "pick a start date after the locked period")
	// ErrNotOn: the shop does not keep stock in the books.
	ErrNotOn = errs.New("STOCK_BOOKS_OFF", "the shop does not keep its stock value in the books")
	// ErrOpeningNothing: there is no stock with a cost price to post.
	ErrOpeningNothing = errs.New("STOCK_OPENING_NOTHING", "there is no stock with a cost price on the start date")
	// ErrOpeningCounterAccount: the opening needs another account than
	// the stock account to post against.
	ErrOpeningCounterAccount = errs.New("STOCK_OPENING_COUNTER_ACCOUNT", "pick the account the opening stock is posted against")
)

// Row is one SKU's stock on a date. UnitCost is nil when the SKU has no
// cost price: its stock cannot be valued.
type Row struct {
	SKUID    string
	SKUCode  string
	Name     string
	Quantity int64
	UnitCost *int64
}

// Value is quantity x unit cost; 0 without a cost price.
func (r Row) Value() int64 {
	if r.UnitCost == nil {
		return 0
	}
	return r.Quantity * *r.UnitCost
}

// Valuation is the stock on hand on a date, at each SKU's cost price that
// day, against the stock account's balance.
type Valuation struct {
	AsOf time.Time
	Rows []Row
	// Total is the value of the rows with a cost price.
	Total int64
	// Unvalued counts the SKUs on hand without a cost price.
	Unvalued int
	// Booked is the stock account's balance; nil when the shop does not
	// keep stock in the books.
	Booked *int64
}

// Difference is the value on hand less what is booked: cost price
// changes (which post nothing), goods without a cost price when they
// moved, and stock from before the start without an opening entry.
func (v Valuation) Difference() *int64 {
	if v.Booked == nil {
		return nil
	}
	d := v.Total - *v.Booked
	return &d
}

// Value builds the valuation of rows on hand (rows with no quantity are
// left out).
func Value(asOf time.Time, rows []Row, booked *int64) Valuation {
	out := Valuation{AsOf: asOf, Booked: booked}
	for _, r := range rows {
		if r.Quantity == 0 {
			continue
		}
		out.Rows = append(out.Rows, r)
		if r.UnitCost == nil {
			out.Unvalued++
			continue
		}
		out.Total += r.Value()
	}
	return out
}
