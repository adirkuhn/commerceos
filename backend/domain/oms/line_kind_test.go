package oms_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/oms"
)

func TestSplitLines_goodsAndCharges(t *testing.T) {
	lines := []oms.SalesOrderLineItem{
		{ID: "p", Kind: oms.LineKindProduct}, {ID: "s", Kind: oms.LineKindShipping},
		{ID: "f", Kind: oms.LineKindFree}, {ID: "fee", Kind: oms.LineKindFee}, {ID: "old"},
	}

	goods, charges := oms.SplitLines(lines)

	assert.Equal(t, []string{"p", "f", "old"}, ids(goods))
	assert.Equal(t, []string{"s", "fee"}, ids(charges))
}

func TestChargeTotalsOf_addsUpShippingAndFees(t *testing.T) {
	lines := []oms.SalesOrderLineItem{
		{Kind: oms.LineKindProduct, TotalMinorUnits: 9999},
		{Kind: oms.LineKindShipping, TotalMinorUnits: 375}, {Kind: oms.LineKindShipping, TotalMinorUnits: 120},
		{Kind: oms.LineKindFee, Name: "Packaging", TotalMinorUnits: 150}, {Kind: oms.LineKindFee, Name: "Packaging", TotalMinorUnits: 50},
		{Kind: oms.LineKindFee, Name: "Discount", TotalMinorUnits: -300},
	}

	assert.Equal(t, oms.ChargeTotals{ShippingMinorUnits: 495, FeeLabel: "Packaging, Discount", FeeMinorUnits: -100}, oms.ChargeTotalsOf(lines))
}

func ids(lines []oms.SalesOrderLineItem) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.ID
	}
	return out
}
