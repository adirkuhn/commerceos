package oms

import (
	"context"
	"time"
)

// UsedShippingMethod is a shipping method the shop's orders came in with:
// the channel's method id (e.g. Woo "flat_rate" or "cb_frozen_delivery"),
// the title the last order showed for it, how many orders used it and
// when the last one did. It is how the shop picks a method by name
// instead of typing its id.
type UsedShippingMethod struct {
	Method     string
	Title      string
	Orders     int
	LastUsedAt time.Time
}

// UsedShippingMethodsReader lists the shipping methods on the tenant's
// orders, most used first; orders without a method are left out.
type UsedShippingMethodsReader interface {
	UsedShippingMethods(ctx context.Context) ([]UsedShippingMethod, error)
}
