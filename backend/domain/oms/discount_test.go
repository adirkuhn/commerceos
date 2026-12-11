package oms_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/oms"
)

func TestSpreadDiscount_proportionalByLineAmount(t *testing.T) {
	assert.Equal(t, []int64{250, 750}, oms.SpreadDiscount([]int64{1000, 3000}, 1000))
}

func TestSpreadDiscount_remainderGoesToTheLargestLine(t *testing.T) {
	// 100/3 each is 33, the cent left goes to the first of the largest.
	assert.Equal(t, []int64{34, 33, 33}, oms.SpreadDiscount([]int64{500, 500, 500}, 100))
	assert.Equal(t, []int64{33, 67}, oms.SpreadDiscount([]int64{100, 200}, 100))
}

func TestSpreadDiscount_neverMoreThanTheLines(t *testing.T) {
	assert.Equal(t, []int64{100, 200}, oms.SpreadDiscount([]int64{100, 200}, 5000))
}

func TestSpreadDiscount_linesWithoutAmountTakeNone(t *testing.T) {
	assert.Equal(t, []int64{0, 100, 0}, oms.SpreadDiscount([]int64{0, 400, -50}, 100))
	assert.Equal(t, []int64{0, 0}, oms.SpreadDiscount([]int64{0, 0}, 100))
	assert.Equal(t, []int64{0, 0}, oms.SpreadDiscount([]int64{10, 20}, 0))
}

func TestDiscountLine_inclusiveRecomputesTheVATAtItsRate(t *testing.T) {
	// €10.90 incl. 9% less €1.09: €9.81 incl. 9% is €0.81 VAT.
	got := oms.DiscountLine(oms.LineAmounts{Subtotal: 1090, SubtotalTax: 90, Total: 1090, TotalTax: 90}, 109, 900, true)

	assert.Equal(t, oms.LineAmounts{Subtotal: 1090, SubtotalTax: 90, Total: 981, TotalTax: 81}, got, "the subtotal keeps the price before discount")
}

func TestDiscountLine_exclusiveRecomputesTheVATOnTop(t *testing.T) {
	got := oms.DiscountLine(oms.LineAmounts{Subtotal: 1000, SubtotalTax: 210, Total: 1000, TotalTax: 210}, 100, 2100, false)

	assert.Equal(t, oms.LineAmounts{Subtotal: 1000, SubtotalTax: 210, Total: 900, TotalTax: 189}, got)
}

func TestDiscountLine_unknownRateScalesTheVAT(t *testing.T) {
	got := oms.DiscountLine(oms.LineAmounts{Subtotal: 1000, SubtotalTax: 210, Total: 1000, TotalTax: 210}, 500, -1, false)

	assert.Equal(t, int64(105), got.TotalTax)
	assert.Equal(t, int64(500), got.Total)
}

func TestPriceCharge_negativeAmountMirrorsAPositiveOne(t *testing.T) {
	assert.Equal(t, oms.PriceCharge(495, 900, true), oms.LineAmounts{Subtotal: 495, SubtotalTax: 41, Total: 495, TotalTax: 41})
	assert.Equal(t, oms.PriceCharge(-495, 900, true), oms.LineAmounts{Subtotal: -495, SubtotalTax: -41, Total: -495, TotalTax: -41})
	assert.Equal(t, oms.PriceCharge(-1000, 2100, false), oms.LineAmounts{Subtotal: -1000, SubtotalTax: -210, Total: -1000, TotalTax: -210})
}
