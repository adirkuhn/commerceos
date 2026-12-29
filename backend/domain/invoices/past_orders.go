package invoices

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Invoicing past paid orders in bulk (#326): orders made before an order
// rule covered them, still without an invoice.

// MaxPastOrders is the most orders one preview or run takes.
const MaxPastOrders = 200

var (
	ErrPastOrdersRange = errs.New("INVOICE_PAST_ORDERS_INVALID_RANGE", "pick a date range: from on or before to")
	// ErrOrderInFiledPeriod: the order is dated in a filed VAT period or a
	// closed year. Issued now, its VAT lands in an open period, so it is
	// invoiced only when the shop says so.
	ErrOrderInFiledPeriod = errs.New("INVOICE_ORDER_IN_FILED_PERIOD", "this order is dated in a filed VAT period or closed year: its VAT would go in the current period")
)

// PastOrderFilter narrows the orders: placed on From..To (shop days,
// both included), and when set, from these channels and payment methods.
type PastOrderFilter struct {
	From, To       time.Time
	Sources        []string
	PaymentMethods []string
}

// Validate checks the range.
func (f PastOrderFilter) Validate() error {
	if f.From.IsZero() || f.To.IsZero() || f.To.Before(f.From) {
		return ErrPastOrdersRange
	}
	return nil
}

// PastOrder is an order without an invoice, not cancelled or failed.
type PastOrder struct {
	SalesOrderID    string
	Number          string
	Source          string
	PaymentMethod   string
	Currency        string
	OccurredAt      time.Time
	TotalMinorUnits int64
}

// PastOrderLister lists the orders a filter takes, oldest first, at most
// limit; more says there were more.
type PastOrderLister interface {
	ListUninvoiced(ctx context.Context, f PastOrderFilter, limit int) (orders []PastOrder, more bool, err error)
}
