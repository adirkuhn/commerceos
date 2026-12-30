// Package tracking is a parcel's journey as its carrier tells it (#407):
// the carrier's own events and, at a pickup point, where the parcel waits.
// A leaf package: domain/shipping and domain/integrations both use it.
package tracking

import (
	"net/url"
	"strings"
	"time"
)

// statusPickupReady is MyParcel's "delivered - ready for pickup".
const statusPickupReady = 8

// Event is one of the carrier's own events: its code (DPD "03", PostNL
// "J05"), the status on MyParcel's scale, its description (in the
// carrier's words, Dutch for PostNL and DPD), where it happened when the
// carrier says (a depot's name), and when.
type Event struct {
	Code        string
	Status      int
	Description string
	Place       string
	At          time.Time
}

// Key identifies an event read again in a later answer: the same code at
// the same time. Different events can share a time (DPD "05" and
// "BetweenDepots"), and the same code can come again later (a second
// delivery attempt).
func (e Event) Key() string {
	return e.Code + "\x00" + e.At.UTC().Format(time.RFC3339Nano)
}

// Address is a place the carrier names: a pickup point.
type Address struct {
	Name, Street, Number, NumberSuffix, PostalCode, City, Country string
}

// complete: enough to find it. A sorting centre or depot only has a name.
func (a Address) complete() bool {
	return a.Name != "" && a.Street != "" && a.PostalCode != "" && a.City != ""
}

// Line is the address on one line: "Main street 12a, 1234 AB City".
func (a Address) Line() string {
	street := strings.TrimSpace(a.Street + " " + a.Number + a.NumberSuffix)
	return street + ", " + strings.TrimSpace(a.PostalCode+" "+a.City)
}

// MapURL is a map search for the place, for the customer's email.
func (a Address) MapURL() string {
	return "https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(a.Name+", "+a.Line())
}

// Same reports whether o is the same place.
func (a Address) Same(o *Address) bool { return o != nil && a == *o }

// PickupPointOf is the pickup point a tracktrace's location names: only at
// a pickup point and with a full address, so a sorting centre or a depot
// is never shown as one.
func PickupPointOf(status int, location *Address) (Address, bool) {
	if status != statusPickupReady || location == nil || !location.complete() {
		return Address{}, false
	}
	return *location, true
}
