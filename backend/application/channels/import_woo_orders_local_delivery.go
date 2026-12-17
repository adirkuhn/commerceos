package channels

import (
	"errors"
	"log"
	"time"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// wooLocalDelivery parses a Woo order's booked own delivery. Invalid
// values are logged and dropped (the valid parts are kept): a bad plugin
// value must never fail the import of the order itself.
// The returned error (already logged) says which values were invalid.
func wooLocalDelivery(wo integrationsDomain.WooOrder, externalOrderID string) (*omsDomain.LocalDelivery, error) {
	raw := wo.LocalDelivery
	d, err := omsDomain.ParseLocalDelivery(raw.Date, raw.Slot, raw.PresenceConfirmedAt)
	if err != nil {
		log.Printf("woo order %s: booked delivery (date %q, slot %q, presence %q): %v", externalOrderID, raw.Date, raw.Slot, raw.PresenceConfirmedAt, err)
	}
	return d, err
}

// applyWooShippingChanges re-syncs the shipping method and the booked
// delivery onto in when Woo's differ from existing (a customer re-booking
// another day, or switching between own delivery and a carrier). Reports
// whether anything changed.
func applyWooShippingChanges(existing omsDomain.SalesOrder, wo integrationsDomain.WooOrder, externalOrderID string, in *appoms.UpdateSalesOrderInput) bool {
	changed := false
	// A blank method from Woo never wipes a known one (same rule as the
	// payment fields).
	if wo.ShippingMethod != "" && wo.ShippingMethod != existing.ShippingMethod {
		method := wo.ShippingMethod
		in.ShippingMethod = &method
		changed = true
	}
	if wo.ShippingMethodTitle != "" && wo.ShippingMethodTitle != existing.ShippingMethodTitle {
		title := wo.ShippingMethodTitle
		in.ShippingMethodTitle = &title
		changed = true
	}
	incoming, err := wooLocalDelivery(wo, externalOrderID)
	// An invalid date never wipes a known booking (same rule as a blank
	// method): only a date that is gone from Woo clears it.
	if errors.Is(err, omsDomain.ErrInvalidDeliveryDate) && existing.LocalDelivery != nil {
		log.Printf("woo order %s: invalid booked delivery date %q, keeping the known booking", externalOrderID, wo.LocalDelivery.Date)
		return changed
	}
	if !sameLocalDelivery(existing.LocalDelivery, incoming) {
		in.LocalDelivery = &appoms.LocalDeliveryUpdate{Delivery: incoming}
		changed = true
	}
	return changed
}

func sameLocalDelivery(a, b *omsDomain.LocalDelivery) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Date.Equal(b.Date) && a.Slot == b.Slot && sameInstant(a.PresenceConfirmedAt, b.PresenceConfirmedAt)
}

func sameInstant(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
