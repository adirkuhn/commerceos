package deliveries_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

func TestHouseNumber(t *testing.T) {
	for name, tc := range map[string]struct{ a1, a2, want string }{
		"number after the street":      {"Damrak 12", "", "12"},
		"a suffix is left off":         {"Damrak 12A", "", "12"},
		"a suffix after a space":       {"Damrak 12 bis", "", "12"},
		"number on the second line":    {"Damrak", "12-3", "12"},
		"no number anywhere":           {"Damrak", "", ""},
		"a street with a number in it": {"Plein 1940 5", "", "5"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, deliveriesDomain.HouseNumber(tc.a1, tc.a2))
		})
	}
}

func TestPlace_Key(t *testing.T) {
	a := deliveriesDomain.Place{Country: "nl", Postcode: "1012 lg", Address1: "Damrak 1"}
	b := deliveriesDomain.Place{Country: "NL", Postcode: "1012LG", Address1: "Damrak 1a"}
	assert.Equal(t, "NL|1012LG|1", a.Key())
	assert.Equal(t, a.Key(), b.Key(), "the same building")
	assert.Empty(t, deliveriesDomain.Place{Country: "NL", Address1: "Damrak 1"}.Key(), "no postcode: nothing to look up")
	assert.Empty(t, deliveriesDomain.Place{Country: "NL", Postcode: "1012LG", Address1: "Damrak"}.Key(), "no number")
}

func TestSlotWindow(t *testing.T) {
	from, to, ok := deliveriesDomain.SlotWindow("09:00", "12:30")
	assert.True(t, ok)
	assert.Equal(t, 9*3600, from)
	assert.Equal(t, 12*3600+30*60, to)

	for _, tc := range [][2]string{{"", ""}, {"09:00", ""}, {"12:00", "09:00"}, {"9h", "10:00"}} {
		_, _, ok := deliveriesDomain.SlotWindow(tc[0], tc[1])
		assert.False(t, ok, tc)
	}
}
