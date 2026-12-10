package oms

import (
	"context"
	"time"
)

// PackedOrder is an order whose packing was finished: when, and by whom
// (an lm2 user id). Powers the packing page's Packed tab.
type PackedOrder struct {
	Order    SalesOrder
	PackedAt time.Time
	PackedBy string
}

// PackedOrderLister lists orders whose (latest) packing finished in
// [from, to), most recently packed first.
type PackedOrderLister interface {
	ListPacked(ctx context.Context, from, to time.Time, limit, offset int) ([]PackedOrder, int64, error)
}
