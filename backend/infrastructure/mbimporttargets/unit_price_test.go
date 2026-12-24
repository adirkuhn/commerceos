package mbimporttargets

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

// Filling a draft from a Moneybird purchase keeps the exact unit price of
// the draft's own lines, and of the purchase's when it has none.
func TestFilledFrom_keepsTheExactUnitPrice(t *testing.T) {
	own := incoming.Line{Description: "Diesel", QuantityMilli: 40250}
	own.SetUnitPriceE4(18790)
	got := filledFrom(incoming.Document{Lines: []incoming.Line{own}}, appmb.Purchase{})
	require.Len(t, got.Lines, 1)
	require.NotNil(t, got.Lines[0].UnitPriceE4)
	assert.Equal(t, int64(18790), *got.Lines[0].UnitPriceE4)

	got = filledFrom(incoming.Document{}, appmb.Purchase{Lines: []appmb.Line{{Description: "Gas", QuantityMilli: 1000, UnitPriceMinor: 123, UnitPriceE4: 12345}}})
	require.Len(t, got.Lines, 1)
	require.NotNil(t, got.Lines[0].UnitPriceE4)
	assert.Equal(t, int64(12345), *got.Lines[0].UnitPriceE4)
}
