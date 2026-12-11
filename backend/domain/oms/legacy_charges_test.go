package oms_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/oms"
)

func TestLegacyChargesOf_theVATLeftOverIsSplitOverShippingAndFee(t *testing.T) {
	o := oms.SalesOrder{ShippingTotalMinorUnits: 400, ShippingMethodTitle: "Flat rate", FeeTotalMinorUnits: 100, FeeLabel: "Ice pack", TaxTotalMinorUnits: 75 + 84 + 21}
	goods := []oms.SalesOrderLineItem{{TotalMinorUnits: 1000, TotalTaxMinorUnits: 75}}

	got := oms.LegacyChargesOf(o, goods)

	assert.Equal(t, []oms.LegacyCharge{
		{Kind: oms.LineKindShipping, Name: "Flat rate", Amount: 400, Tax: 84},
		{Kind: oms.LineKindFee, Name: "Ice pack", Amount: 100, Tax: 21},
	}, got)
}

func TestLegacyChargesOf_inTheGoodsPriceMode(t *testing.T) {
	o := oms.SalesOrder{ShippingTotalMinorUnits: 605, TaxTotalMinorUnits: 210 + 105}
	goods := []oms.SalesOrderLineItem{{TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true}}

	assert.Equal(t, []oms.LegacyCharge{{Kind: oms.LineKindShipping, Amount: 605, Tax: 105, Inclusive: true}}, oms.LegacyChargesOf(o, goods))
}

func TestLegacyChargesOf_shippingAtZeroBesideTaxedGoodsFollowsThem(t *testing.T) {
	o := oms.SalesOrder{ShippingTotalMinorUnits: 495, TaxTotalMinorUnits: 90}
	goods := []oms.SalesOrderLineItem{{TotalMinorUnits: 1000, TotalTaxMinorUnits: 90}}

	assert.Equal(t, []oms.LegacyCharge{{Kind: oms.LineKindShipping, Amount: 495, Inclusive: true, AtGoodsVAT: true}}, oms.LegacyChargesOf(o, goods))
}

func TestLegacyChargesOf_noVATAnywhereStaysAtZero(t *testing.T) {
	o := oms.SalesOrder{ShippingTotalMinorUnits: 495}
	goods := []oms.SalesOrderLineItem{{TotalMinorUnits: 1000}}

	assert.Equal(t, []oms.LegacyCharge{{Kind: oms.LineKindShipping, Amount: 495}}, oms.LegacyChargesOf(o, goods))
}

func TestLegacyChargesOf_nothingToLine(t *testing.T) {
	assert.Nil(t, oms.LegacyChargesOf(oms.SalesOrder{TaxTotalMinorUnits: 90}, nil))
}

func TestUnlinedFee_isWhatTheTotalHoldsBeyondGoodsVATAndShipping(t *testing.T) {
	o := oms.SalesOrder{TotalMinorUnits: 1600, TaxTotalMinorUnits: 100, ShippingTotalMinorUnits: 400}
	goods := []oms.SalesOrderLineItem{{TotalMinorUnits: 494}, {TotalMinorUnits: 486}}

	assert.Equal(t, int64(120), oms.UnlinedFee(o, goods))
}
