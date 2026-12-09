package oms

import (
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// LocalDeliveryUpdate sets an order's booked own delivery; a nil Delivery
// clears it. A nil *LocalDeliveryUpdate on UpdateSalesOrderInput leaves the
// delivery unchanged.
type LocalDeliveryUpdate struct {
	Delivery *omsDomain.LocalDelivery
}

// applyLocalDelivery books (or clears) the delivery on updated, through the
// domain rule that keeps ShipByDate on the delivery day, and writes the
// resulting columns.
func applyLocalDelivery(fields map[string]any, updated *omsDomain.SalesOrder, in *LocalDeliveryUpdate) {
	if in == nil {
		return
	}
	updated.BookLocalDelivery(in.Delivery)

	var date, presenceConfirmed *time.Time
	var start, end string
	if d := updated.LocalDelivery; d != nil {
		day := d.Date
		date = &day
		start, end = d.Slot.Start, d.Slot.End
		presenceConfirmed = d.PresenceConfirmedAt
	}
	fields["delivery_date"] = date
	fields["delivery_slot_start"] = start
	fields["delivery_slot_end"] = end
	fields["delivery_presence_confirmed_at"] = presenceConfirmed
	fields["ship_by_date"] = updated.ShipByDate
}
