package oms

import "github.com/adirkuhn/commerceos/domain/errs"

// QueueView splits the picking and packing queues: frozen orders (any
// line in a cold-chain category) go out on a delivery appointment and are
// worked on their own; regular is everything else.
type QueueView string

const (
	QueueViewAll     QueueView = "all"
	QueueViewRegular QueueView = "regular"
	QueueViewFrozen  QueueView = "frozen"
)

var ErrQueueViewUnknown = errs.New("QUEUE_VIEW_UNKNOWN", "queue view must be all, regular or frozen")

// ParseQueueView reads a view from a request; empty is all.
func ParseQueueView(raw string) (QueueView, error) {
	switch QueueView(raw) {
	case "", QueueViewAll:
		return QueueViewAll, nil
	case QueueViewRegular, QueueViewFrozen:
		return QueueView(raw), nil
	}
	return "", ErrQueueViewUnknown
}

// Narrow applies the view to a queue filter. coldChain are the categories
// marked cold chain (their subcategories count too). The frozen view runs
// by delivery appointment: date, then slot.
func (v QueueView) Narrow(f *ListSalesOrdersFilter, coldChain []string) {
	switch v {
	case QueueViewRegular:
		f.ColdChain = &ColdChainFilter{CategoryIDs: coldChain, Has: false}
	case QueueViewFrozen:
		f.ColdChain = &ColdChainFilter{CategoryIDs: coldChain, Has: true}
		f.SortBy, f.SortDir = SalesOrderSortDelivery, SortAsc
	}
}

// ColdChainFilter narrows orders by whether any line's product sits in one
// of CategoryIDs or a category below one (Has), or none does (!Has).
type ColdChainFilter struct {
	CategoryIDs []string
	Has         bool
}
