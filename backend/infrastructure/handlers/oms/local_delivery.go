package oms

import (
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// toGenLocalDelivery maps an order's booked own delivery; nil when the
// order ships by carrier.
func toGenLocalDelivery(d *omsDomain.LocalDelivery) *genoms.LocalDelivery {
	if d == nil {
		return nil
	}
	return &genoms.LocalDelivery{
		Date:                openapi_types.Date{Time: d.Date},
		SlotStart:           d.Slot.Start,
		SlotEnd:             d.Slot.End,
		PresenceConfirmedAt: d.PresenceConfirmedAt,
	}
}

// fromGenDate maps an optional `format: date` query param to the calendar
// day (UTC midnight).
func fromGenDate(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	return &day
}
