package oms

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// PackedOrder is an order whose packing was finished: when, and by whom
// (an lm2 user id). Powers the packing page's Packed tab.
type PackedOrder struct {
	Order    SalesOrder
	PackedAt time.Time
	PackedBy string
	// SessionID is that finished packing session (what was scanned).
	SessionID string
}

// PackedOrdersFilter narrows the Packed tab: packing finished in
// [From, To), frozen or regular orders only (Frozen nil: both), and
// Search on the order number or customer name.
type PackedOrdersFilter struct {
	From, To time.Time
	Frozen   *FrozenFilter
	Search   string
}

// PackedOrderLister lists the orders whose (latest) packing matches the
// filter, most recently packed first.
type PackedOrderLister interface {
	ListPacked(ctx context.Context, f PackedOrdersFilter, limit, offset int) ([]PackedOrder, int64, error)
}

// ErrPackedDayInvalid: the Packed tab's days must be calendar dates, the
// range not ending before it starts.
var ErrPackedDayInvalid = errs.New("PACKED_DAY_INVALID", "from and to must be dates like 2026-12-10, to not before from")
