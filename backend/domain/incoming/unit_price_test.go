package incoming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

func TestSetUnitPriceE4_SplitsIntoCentsAndFraction(t *testing.T) {
	for _, c := range []struct {
		e4, minor, frac int64
	}{
		{18790, 188, -10},  // 1.879
		{18800, 188, 0},    // 1.88
		{18750, 188, -50},  // 1.875 rounds away from zero
		{18749, 187, 49},   // 1.8749
		{-18790, -188, 10}, // -1.879
		{-18750, -188, 50}, // -1.875
		{1234, 12, 34},     // 0.1234
		{0, 0, 0},
	} {
		var l incoming.Line
		l.SetUnitPriceE4(c.e4)
		assert.Equal(t, c.minor, l.UnitPriceMinor, "cents of %d", c.e4)
		assert.Equal(t, c.frac, l.UnitPriceFractionE4, "fraction of %d", c.e4)
		assert.Equal(t, c.e4, l.UnitPriceE4())
	}
}

func TestUnitPriceE4_WholeCentsWithoutFraction(t *testing.T) {
	assert.Equal(t, int64(18800), incoming.Line{UnitPriceMinor: 188}.UnitPriceE4())
}

func TestAmount_QuantityTimesExactPriceRoundedOnce(t *testing.T) {
	l := incoming.Line{QuantityMilli: 40250}
	l.SetUnitPriceE4(18790)
	assert.Equal(t, int64(7563), l.Amount(), "40.25 x 1.879 = 75.62975")

	l.SetUnitPriceE4(-18790)
	assert.Equal(t, int64(-7563), l.Amount(), "negative rounds away from zero")

	assert.Equal(t, int64(7567), incoming.Line{QuantityMilli: 40250, UnitPriceMinor: 188}.Amount(), "whole cents as before")
	assert.Equal(t, int64(3), incoming.Line{QuantityMilli: 1500, UnitPriceMinor: 2}.Amount(), "1.5 x 0.02 = 0.03")
}

func TestTotals_FuelReceiptWithFourDecimalPrice(t *testing.T) {
	l := line("diesel", 40250, 0, 2100)
	l.SetUnitPriceE4(18790)
	d := draft(t, incoming.Receipt, l)
	d.PricesIncludeTax = true
	tot := d.Totals()
	assert.Equal(t, int64(7563), tot.Gross)
	assert.Equal(t, int64(1313), tot.VAT)
	assert.Equal(t, int64(6250), tot.Net)
}

func TestRevise_KeepsTheExactPriceAndNormalisesIt(t *testing.T) {
	l := line("diesel", 40250, 187, 2100)
	l.UnitPriceFractionE4 = 90 // 1.879 written as 187 + 90, out of range
	d := draft(t, incoming.Receipt, l)
	require.Len(t, d.Lines, 1)
	assert.Equal(t, int64(188), d.Lines[0].UnitPriceMinor)
	assert.Equal(t, int64(-10), d.Lines[0].UnitPriceFractionE4)
	assert.Equal(t, int64(18790), d.Lines[0].UnitPriceE4())
}

func TestParseUnitPrice(t *testing.T) {
	for in, want := range map[string]int64{
		"1.879": 18790, "1.88": 18800, "10": 100000, "10.00": 100000, "0.1234": 1234,
		"-1.879": -18790, "-0.05": -500, " 2.5 ": 25000,
	} {
		got, err := incoming.ParseUnitPrice(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	_, err := incoming.ParseUnitPrice("1.87999")
	assert.ErrorIs(t, err, incoming.ErrUnitPriceTooPrecise)
	for _, bad := range []string{"", "1,879", "abc", "1.", ".5", "1.2.3", "--1", "99999999999999999"} {
		_, err := incoming.ParseUnitPrice(bad)
		assert.ErrorIs(t, err, incoming.ErrUnitPriceInvalid, bad)
	}
}

func TestUnitPriceDecimal(t *testing.T) {
	l := incoming.Line{}
	l.SetUnitPriceE4(18790)
	assert.Equal(t, "1.879", l.UnitPrice())
	assert.Equal(t, "1.88", incoming.Line{UnitPriceMinor: 188}.UnitPrice())
	assert.Equal(t, "10.00", incoming.Line{UnitPriceMinor: 1000}.UnitPrice())
}
