package deliveries

import (
	"cmp"
	"slices"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// DeliverableStatuses are the order statuses still on a delivery day:
// everything except cancelled, failed and refunded (the booking plugin
// frees those places too).
func DeliverableStatuses() []omsDomain.SalesOrderStatus {
	return []omsDomain.SalesOrderStatus{
		omsDomain.SalesOrderStatusPending, omsDomain.SalesOrderStatusProcessing, omsDomain.SalesOrderStatusOnHold,
		omsDomain.SalesOrderStatusShipped, omsDomain.SalesOrderStatusCompleted, omsDomain.SalesOrderStatusPartiallyRefunded,
	}
}

// AssignedDeliverableStatuses are the extra statuses on a delivery day
// for an order given to a courier: still to be paid, the courier brings
// it and it is paid in cash or by invoice on delivery. Unassigned, such an
// order stays off the day.
func AssignedDeliverableStatuses() []omsDomain.SalesOrderStatus {
	return []omsDomain.SalesOrderStatus{omsDomain.SalesOrderStatusAwaitingPayment}
}

// Stop is one order on a delivery day: who, where, when, and what to
// bring.
type Stop struct {
	Order omsDomain.SalesOrder
	Lines []StopLine
}

// StopLine is one item to bring; ColdChain marks it to pack and load cold.
type StopLine struct {
	Name string
	// SKUID is nil for a line not linked to a SKU (a free line).
	SKUID     *string
	SKUCode   string
	Quantity  int64
	ColdChain bool
}

// HasColdChain reports whether any item travels cold.
func (s Stop) HasColdChain() bool {
	return slices.ContainsFunc(s.Lines, func(l StopLine) bool { return l.ColdChain })
}

// Day is one delivery day's stops, in driving order: by time range start
// (a stop with no range last), then order number.
type Day struct {
	Date  time.Time
	Stops []Stop
}

// NewDay sorts the stops into driving order.
func NewDay(date time.Time, stops []Stop) Day {
	slices.SortStableFunc(stops, func(a, b Stop) int {
		if c := cmp.Compare(slotKey(a), slotKey(b)); c != 0 {
			return c
		}
		return cmp.Compare(a.Order.Number, b.Order.Number)
	})
	return Day{Date: date, Stops: stops}
}

func slotKey(s Stop) string {
	if d := s.Order.LocalDelivery; d != nil && d.Slot.Start != "" {
		return d.Slot.Start
	}
	return "99:99"
}
