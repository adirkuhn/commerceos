package recognize

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// An e-invoice price of 3 or 4 decimals (1.879 per litre) keeps them; the
// price in cents is it rounded.
func TestELine_KeepsUpTo4DecimalsOfThePrice(t *testing.T) {
	l := eLine("Diesel", "40.25", "1.879", "", "75.63", "21")
	assert.Equal(t, sure(Amount(188)), l.Price)
	assert.Equal(t, int64(18790), l.PriceE4)
	assert.Equal(t, int64(18790), l.UnitPriceE4())

	l = eLine("Diesel", "1", "18.79", "10", "1.88", "21")
	assert.Equal(t, int64(18790), l.UnitPriceE4(), "per base quantity")

	l = eLine("Gas", "1", "0.123456", "", "0.12", "21")
	assert.Equal(t, int64(1235), l.UnitPriceE4(), "more decimals are rounded to 4")

	l = eLine("Paper", "2", "50.0000", "", "100", "21")
	assert.Equal(t, int64(0), l.PriceE4, "whole cents need no more")
	assert.Equal(t, int64(500000), l.UnitPriceE4())
}

// A price in cents whose finer price no longer matches it (changed by a
// reader that knows only cents) is taken in cents.
func TestUnitPriceE4_FallsBackToCents(t *testing.T) {
	assert.Equal(t, int64(18800), Line{Price: sure(Amount(188))}.UnitPriceE4())
	assert.Equal(t, int64(19000), Line{Price: sure(Amount(190)), PriceE4: 18790}.UnitPriceE4())
}

func TestAsPrinted_TurnsTheFinePriceAroundToo(t *testing.T) {
	e := Extraction{TotalInclTax: sure(Amount(-7563)), Lines: []Line{eLine("Diesel", "40.25", "-1.879", "", "-75.63", "21")}}
	asPrinted(&e)
	assert.Equal(t, int64(18790), e.Lines[0].UnitPriceE4())
}
