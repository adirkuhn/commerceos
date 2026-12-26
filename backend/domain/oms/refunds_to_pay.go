package oms

import (
	"context"
	"slices"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Refunds to pay (#295, part 2): every refund the customer is still owed
// (state open: not paid, not dismissed), across the shop's orders, with
// what staff need to pay it by hand or follow it up.

// RefundToPay is one open refund with its order's facts for the list.
type RefundToPay struct {
	Refund SalesOrderRefund
	// The order it belongs to.
	OrderNumber    string
	OrderedAt      time.Time
	CustomerID     *string
	CustomerName   string
	PaymentMethod  string
	SalesChannelID *string
	SalesChannel   string
	// Where the order came from (sales_order_origins.origin) and, for an
	// imported one, its id there.
	Origin          string
	ExternalOrderID string
	// ShopOrderURL is the order in the shop's own admin (WooCommerce), ""
	// when there is none.
	ShopOrderURL string
}

// RefundsToPayFilter narrows the list. States are dispatch states (as
// SalesOrderRefund.Dispatch reads them) among the open ones; Route a
// route key, or RouteNone for refunds without one.
type RefundsToPayFilter struct {
	States         []DispatchState
	Route          *string
	SalesChannelID *string
	Page           int
	PerPage        int
}

// RouteNone filters refunds whose order has no route (paid by hand only).
const RouteNone = "none"

// MaxRefundsToPayPerPage caps one page of the list.
const MaxRefundsToPayPerPage = 200

var ErrRefundsToPayStateInvalid = errs.New("REFUNDS_TO_PAY_STATE_INVALID", "a refund still to pay is pending, by hand, failed or to check by hand")

// OpenDispatchStates are the dispatch states an open refund can be in.
func OpenDispatchStates() []DispatchState {
	return []DispatchState{DispatchPending, DispatchByHand, DispatchFailed, DispatchCheckByHand}
}

// Normalize checks the filter and fills in the page defaults.
func (f RefundsToPayFilter) Normalize() (RefundsToPayFilter, error) {
	for _, s := range f.States {
		if !slices.Contains(OpenDispatchStates(), s) {
			return f, ErrRefundsToPayStateInvalid
		}
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = 50
	}
	f.PerPage = min(f.PerPage, MaxRefundsToPayPerPage)
	return f, nil
}

// RefundsToPayPage is one page of the list. Total counts every refund the
// filter matches; ByState counts the open refunds per dispatch state for
// the other filters (route, sales channel), so the state choices show
// what each holds.
type RefundsToPayPage struct {
	Refunds []RefundToPay
	Total   int64
	ByState map[DispatchState]int64
}

// RefundsToPayRepository reads the list in the caller's tenant.WithTenant
// transaction: one query for the page, one for the counts.
type RefundsToPayRepository interface {
	ListToPay(ctx context.Context, f RefundsToPayFilter) (RefundsToPayPage, error)
}
