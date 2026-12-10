package repositories

import (
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// setLocalDelivery stores an order's booked own delivery on its
// delivery_* columns; nil leaves them empty (no delivery).
func (m *salesOrderModel) setLocalDelivery(d *omsDomain.LocalDelivery) {
	if d == nil {
		return
	}
	day := d.Date
	m.DeliveryDate = &day
	m.DeliverySlotStart, m.DeliverySlotEnd = d.Slot.Start, d.Slot.End
	m.DeliveryPresenceConfirmedAt = d.PresenceConfirmedAt
}

// localDelivery reads the delivery_* columns back: no date means no
// delivery.
func (m salesOrderModel) localDelivery() *omsDomain.LocalDelivery {
	if m.DeliveryDate == nil {
		return nil
	}
	day := time.Date(m.DeliveryDate.Year(), m.DeliveryDate.Month(), m.DeliveryDate.Day(), 0, 0, 0, 0, time.UTC)
	return &omsDomain.LocalDelivery{
		Date:                day,
		Slot:                omsDomain.DeliverySlot{Start: m.DeliverySlotStart, End: m.DeliverySlotEnd},
		PresenceConfirmedAt: m.DeliveryPresenceConfirmedAt,
	}
}
