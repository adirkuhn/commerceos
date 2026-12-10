package oms

import "github.com/adirkuhn/commerceos/domain/errs"

// QueueView splits the picking and packing queues: frozen orders are the
// ones the shop delivers itself on an appointment (every frozen shipment
// does), worked on their own and by delivery date; regular is everything
// else.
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

// Narrow applies the view to a queue filter. ownDeliveryMethods are the
// shop's own-delivery shipping methods. The frozen view runs by delivery
// appointment: date, then slot.
func (v QueueView) Narrow(f *ListSalesOrdersFilter, ownDeliveryMethods []string) {
	switch v {
	case QueueViewRegular:
		f.Frozen = &FrozenFilter{OwnDeliveryMethods: ownDeliveryMethods, Has: false}
	case QueueViewFrozen:
		f.Frozen = &FrozenFilter{OwnDeliveryMethods: ownDeliveryMethods, Has: true}
		f.SortBy, f.SortDir = SalesOrderSortDelivery, SortAsc
	}
}

// FrozenFilter narrows orders to the frozen ones (Has) or the rest
// (!Has). Frozen: the order has a delivery appointment, or goes by one of
// OwnDeliveryMethods (its appointment not booked yet).
type FrozenFilter struct {
	OwnDeliveryMethods []string
	Has                bool
}
