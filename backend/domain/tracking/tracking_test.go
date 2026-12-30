package tracking_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/tracking"
)

func address() tracking.Address {
	return tracking.Address{Name: "Corner shop", Street: "Main street", Number: "12", NumberSuffix: "a", PostalCode: "1234 AB", City: "ENSCHEDE", Country: "NL"}
}

// #407: the tracktrace's top-level location is the pickup point only at a
// pickup point (status 8) and with a full address: a sorting centre or a
// depot only ever has a name.
func TestPickupPointOf(t *testing.T) {
	a := address()
	got, ok := tracking.PickupPointOf(8, &a)
	assert.True(t, ok)
	assert.Equal(t, a, got)

	for name, tc := range map[string]struct {
		status int
		loc    *tracking.Address
	}{
		"no location":      {8, nil},
		"a depot":          {8, &tracking.Address{Name: "Depot"}},
		"no street":        {8, &tracking.Address{Name: "Shop", PostalCode: "1234 AB", City: "X"}},
		"no postal code":   {8, &tracking.Address{Name: "Shop", Street: "S", City: "X"}},
		"no city":          {8, &tracking.Address{Name: "Shop", Street: "S", PostalCode: "1234 AB"}},
		"no name":          {8, &tracking.Address{Street: "S", PostalCode: "1234 AB", City: "X"}},
		"delivered":        {7, &a},
		"out for delivery": {5, &a},
	} {
		t.Run(name, func(t *testing.T) {
			_, ok := tracking.PickupPointOf(tc.status, tc.loc)
			assert.False(t, ok)
		})
	}
}

func TestAddress_Line(t *testing.T) {
	assert.Equal(t, "Main street 12a, 1234 AB ENSCHEDE", address().Line())
	b := address()
	b.Number, b.NumberSuffix = "", ""
	assert.Equal(t, "Main street, 1234 AB ENSCHEDE", b.Line())
}

func TestAddress_MapURL(t *testing.T) {
	assert.Equal(t, "https://www.google.com/maps/search/?api=1&query=Corner+shop%2C+Main+street+12a%2C+1234+AB+ENSCHEDE",
		address().MapURL())
}

func TestAddress_Same(t *testing.T) {
	a := address()
	assert.True(t, a.Same(&a))
	assert.False(t, a.Same(nil))
	b := a
	b.Street = "Other"
	assert.False(t, a.Same(&b))
}

// Each event is stored once: the same code at the same time is the same
// event, read again. Two events at one time with different codes are two.
func TestEvent_Key(t *testing.T) {
	at := time.Date(2026, 12, 29, 16, 36, 35, 0, time.UTC)
	a := tracking.Event{Code: "05", Status: 5, At: at}
	assert.Equal(t, a.Key(), tracking.Event{Code: "05", Status: 5, Description: "Onderweg", At: at}.Key())
	assert.NotEqual(t, a.Key(), tracking.Event{Code: "BetweenDepots", Status: 3, At: at}.Key())
	assert.NotEqual(t, a.Key(), tracking.Event{Code: "05", At: at.Add(time.Second)}.Key())
}
