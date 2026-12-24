package incoming

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A change from 1.88 to 1.879 is an edit of the line, though both are 188
// cents.
func TestSameContent_ComparesTheExactPrice(t *testing.T) {
	a := Line{Description: "diesel", QuantityMilli: 40250, UnitPriceMinor: 188}
	b := a
	b.SetUnitPriceE4(18790)
	assert.False(t, sameContent(a, b))
	assert.True(t, sameContent(b, b))
	assert.Equal(t, []LineOrigin{{}}, edited([]LineOrigin{{Source: "ai"}}, []Line{a}, []Line{b}))
}
