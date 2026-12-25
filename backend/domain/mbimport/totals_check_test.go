package mbimport_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/mbimport"
)

func TestTotalStatusOf_FiledFirst(t *testing.T) {
	assert.Equal(t, mbimport.TotalFiled, mbimport.TotalStatusOf(false, false, false, true), "never changed, whatever else")
	assert.Equal(t, mbimport.TotalNotConnected, mbimport.TotalStatusOf(false, false, false, false))
	assert.Equal(t, mbimport.TotalNotFound, mbimport.TotalStatusOf(true, false, false, false))
	assert.Equal(t, mbimport.TotalCheckByHand, mbimport.TotalStatusOf(true, true, false, false))
	assert.Equal(t, mbimport.TotalCorrect, mbimport.TotalStatusOf(true, true, true, false))

	assert.True(t, mbimport.TotalNotConnected.Typeable())
	assert.True(t, mbimport.TotalNotFound.Typeable())
	assert.True(t, mbimport.TotalCheckByHand.Typeable())
	assert.False(t, mbimport.TotalCorrect.Typeable(), "Moneybird's own amounts are taken")
	assert.False(t, mbimport.TotalFiled.Typeable(), "never changed")
}

// The made-up 4 x 1.3625 incl. 9% as imported before #301 (5.44), its PDF
// saying 5.45: net 5.00, VAT 0.45.
func TestTypedCharges_OneRate(t *testing.T) {
	got, err := mbimport.TypedCharges([]mbimport.TypedLine{{AmountMinor: 544, RateBP: 900}}, true, 545, nil)
	require.NoError(t, err)
	require.Len(t, got.Lines, 1)
	assert.Equal(t, mbimport.Charge{Net: 500, VAT: 45}, got.Lines[0])
	assert.Equal(t, int64(500), got.Net)
	assert.Equal(t, int64(45), got.VAT)
	assert.False(t, got.Differs())
}

// Prices without VAT: the lines' nets, the cent put on the largest.
func TestTypedCharges_PricesWithoutVATSpreadOverLines(t *testing.T) {
	lines := []mbimport.TypedLine{{AmountMinor: 1000, RateBP: 2100}, {AmountMinor: 233, RateBP: 2100}}
	got, err := mbimport.TypedCharges(lines, false, 1493, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(1493), got.Net+got.VAT)
	assert.Equal(t, int64(259), got.VAT, "21% of 14.93 incl. is 2.59")
	assert.Equal(t, int64(1234), got.Lines[0].Net+got.Lines[1].Net)
	assert.Equal(t, int64(233), got.Lines[1].Net, "the small line keeps its amount")
}

func TestTypedCharges_SeveralRatesNeedEachRate(t *testing.T) {
	lines := []mbimport.TypedLine{{AmountMinor: 544, RateBP: 900}, {AmountMinor: 1210, RateBP: 2100}}
	_, err := mbimport.TypedCharges(lines, true, 1755, nil)
	assert.ErrorIs(t, err, mbimport.ErrTypedPerRate)

	_, err = mbimport.TypedCharges(lines, true, 1755, map[int]int64{900: 545, 2100: 1209})
	assert.ErrorIs(t, err, mbimport.ErrTypedRates, "they add up to 17.54")
	_, err = mbimport.TypedCharges(lines, true, 1755, map[int]int64{900: 545, 600: 1210})
	assert.ErrorIs(t, err, mbimport.ErrTypedRates, "no line at 6%")
	_, err = mbimport.TypedCharges(lines, true, 545, map[int]int64{900: 545})
	assert.ErrorIs(t, err, mbimport.ErrTypedRates, "a rate left out")

	got, err := mbimport.TypedCharges(lines, true, 1755, map[int]int64{900: 545, 2100: 1210})
	require.NoError(t, err)
	assert.Equal(t, mbimport.Charge{Net: 500, VAT: 45}, got.Lines[0])
	assert.Equal(t, mbimport.Charge{Net: 1000, VAT: 210}, got.Lines[1])
}

func TestTypedCharges_RefusesWhatIsNotRounding(t *testing.T) {
	_, err := mbimport.TypedCharges([]mbimport.TypedLine{{AmountMinor: 544, RateBP: 900}}, true, 600, nil)
	assert.ErrorIs(t, err, mbimport.ErrTypedNotRounding)
}

// A credit note imported: negative lines round the same way.
func TestTypedCharges_ACreditNote(t *testing.T) {
	got, err := mbimport.TypedCharges([]mbimport.TypedLine{{AmountMinor: -544, RateBP: 900}}, true, -545, nil)
	require.NoError(t, err)
	assert.Equal(t, mbimport.Charge{Net: -500, VAT: -45}, got.Lines[0])
}
