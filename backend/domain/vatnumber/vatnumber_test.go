package vatnumber_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/vatnumber"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"NL123456789B01":         "NL123456789B01",
		" NL 1234.56.789.B01 ":   "NL123456789B01",
		"nl123456789b01":         "NL123456789B01",
		"NL-1234 56 789-b01":     "NL123456789B01",
		"BE 0123.456.789":        "BE0123456789",
		"nl 123456789\tb01": "NL123456789B01",
		"":                       "",
		"  ":                     "",
	} {
		assert.Equal(t, want, vatnumber.Normalize(in), in)
	}
}

func TestKey_isNoneForWhatIsNoVATNumber(t *testing.T) {
	for _, in := range []string{"", "n/a", "-", "0", "NL12", "geen btw-nummer"} {
		assert.Empty(t, vatnumber.Key(in), in)
	}
	assert.Equal(t, "NL123456789B01", vatnumber.Key("nl 1234.56.789.b01"))
}

func TestSame(t *testing.T) {
	assert.True(t, vatnumber.Same("NL 1234.56.789.B01", "nl123456789b01"))
	assert.False(t, vatnumber.Same("NL123456789B01", "NL123456789B02"))
	assert.False(t, vatnumber.Same("", ""), "no number is never the same number")
	assert.False(t, vatnumber.Same("n/a", "N/A"))
}
