package oms

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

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
// shop's own-delivery shipping methods. A queue runs oldest order first,
// the one that waited longest (#393); the frozen view by delivery
// appointment: date, then slot, then oldest first.
func (v QueueView) Narrow(f *ListSalesOrdersFilter, ownDeliveryMethods []string) {
	f.SortBy, f.SortDir = SalesOrderSortOccurredAt, SortAsc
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

// QueueDay narrows the frozen view to one delivery day. The zero value
// lists every day.
type QueueDay struct {
	// Date: the booked delivery day (only its Y/M/D matter).
	Date *time.Time
	// Unscheduled: orders whose appointment is not booked yet.
	Unscheduled bool
	// Next: the queue's next delivery day -- the earliest booked day
	// still in the queue (an overdue day first, it still has work), or
	// every day when nothing is booked. See Resolve.
	Next bool
}

// The raw values of a QueueDay besides a date.
const (
	QueueDayAll         = "all"
	QueueDayUnscheduled = "none"
	QueueDayNext        = "next"
)

var ErrQueueDayInvalid = errs.New("QUEUE_DAY_INVALID", "the delivery day must be a date (YYYY-MM-DD), none, next or all")

// ParseQueueDay reads a day from a request: empty or all is every day,
// none the orders not booked yet, next the next delivery day, else a
// date.
func ParseQueueDay(raw string) (QueueDay, error) {
	switch raw {
	case "", QueueDayAll:
		return QueueDay{}, nil
	case QueueDayUnscheduled:
		return QueueDay{Unscheduled: true}, nil
	case QueueDayNext:
		return QueueDay{Next: true}, nil
	}
	d, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return QueueDay{}, ErrQueueDayInvalid
	}
	return QueueDay{Date: &d}, nil
}

// DeliveryDayCount is how many orders of a frozen queue are delivered on
// one day; Date nil counts the orders not booked yet.
type DeliveryDayCount struct {
	Date  *time.Time
	Count int64
}

// Resolve turns Next into the earliest booked day of days (the frozen
// queue's days, earliest first, as SalesOrderDayCounter returns them),
// or every day when none is booked. Any other day is returned as is.
func (d QueueDay) Resolve(days []DeliveryDayCount) QueueDay {
	if !d.Next {
		return d
	}
	for _, day := range days {
		if day.Date != nil {
			date := *day.Date
			return QueueDay{Date: &date}
		}
	}
	return QueueDay{}
}

// Narrow applies the day to a queue filter (Next must be resolved first).
func (d QueueDay) Narrow(f *ListSalesOrdersFilter) {
	switch {
	case d.Unscheduled:
		f.DeliveryUnscheduled = true
	case d.Date != nil:
		date := *d.Date
		f.DeliveryFrom, f.DeliveryTo = &date, &date
	}
}

// String is the day as a request carries it: a date, none, or all.
func (d QueueDay) String() string {
	switch {
	case d.Unscheduled:
		return QueueDayUnscheduled
	case d.Date != nil:
		return d.Date.Format(time.DateOnly)
	case d.Next:
		return QueueDayNext
	}
	return QueueDayAll
}
