package storefront

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	storefrontDomain "github.com/adirkuhn/commerceos/domain/storefront"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func pricingCodes() []vat.Code {
	return []vat.Code{
		{ID: "high", Kind: vat.Sales, RateBasisPoints: 2100, Active: true},
		{ID: "low", Kind: vat.Sales, RateBasisPoints: 900, Active: true, IsDefault: true},
	}
}

func strp(s string) *string { return &s }

func TestPriceCart_couponIsSpreadAndVATIsOnWhatIsPaid(t *testing.T) {
	items := []storefrontDomain.CartItem{
		{SKUID: "a", Quantity: 1, PriceMinorUnits: 3000, VATCodeID: strp("low")},
		{SKUID: "b", Quantity: 1, PriceMinorUnits: 1000, VATCodeID: strp("high")},
	}

	p := priceCart(items, pricingCodes(), 400, 0, "", true)

	require.Len(t, p.LineItems, 2)
	assert.Equal(t, int64(3000), p.LineItems[0].SubtotalMinorUnits, "the price before the coupon stays")
	assert.Equal(t, int64(2700), p.LineItems[0].TotalMinorUnits)
	assert.Equal(t, int64(243), p.LineItems[0].TotalTaxMinorUnits)
	assert.Equal(t, int64(900), p.LineItems[1].TotalMinorUnits)
	assert.Equal(t, int64(189), p.LineItems[1].TotalTaxMinorUnits)
	assert.Equal(t, int64(432), p.Tax)
	assert.Equal(t, int64(3600+432), p.Total, "no VAT on the coupon")
	assert.Empty(t, p.ChargeLines)
}

func TestPriceCart_shippingIncludingVATIsSplitOverTheGoods(t *testing.T) {
	items := []storefrontDomain.CartItem{
		{SKUID: "a", Quantity: 3, PriceMinorUnits: 1000}, // the default, 9%
		{SKUID: "b", Quantity: 1, PriceMinorUnits: 1000, VATCodeID: strp("high")},
	}

	p := priceCart(items, pricingCodes(), 0, 695, "Standard", true)

	require.Len(t, p.ChargeLines, 2)
	low, high := p.ChargeLines[0], p.ChargeLines[1]
	assert.Equal(t, omsDomain.LineKindShipping, low.Kind)
	assert.Equal(t, "Standard", low.Name)
	assert.Equal(t, "low", *low.VATCodeID)
	assert.Equal(t, int64(522), low.TotalMinorUnits)
	assert.Equal(t, int64(43), *low.TotalTaxMinorUnits)
	assert.True(t, low.TotalIncludesTax)
	assert.Equal(t, "high", *high.VATCodeID)
	assert.Equal(t, int64(173), high.TotalMinorUnits)
	assert.Equal(t, int64(30), *high.TotalTaxMinorUnits)
	assert.Equal(t, int64(270+210+43+30), p.Tax)
	assert.Equal(t, int64(4000+480+695), p.Total, "the shopper pays the shipping price shown")
}

func TestPriceCart_shippingExcludingVATHasItOnTop(t *testing.T) {
	items := []storefrontDomain.CartItem{{SKUID: "a", Quantity: 1, PriceMinorUnits: 1000}}

	p := priceCart(items, pricingCodes(), 0, 500, "", false)

	require.Len(t, p.ChargeLines, 1)
	assert.Equal(t, int64(45), *p.ChargeLines[0].TotalTaxMinorUnits)
	assert.False(t, p.ChargeLines[0].TotalIncludesTax)
	assert.Equal(t, int64(1000+90+500+45), p.Total)
}

func TestPriceCart_noShippingNoChargeLine(t *testing.T) {
	p := priceCart([]storefrontDomain.CartItem{{SKUID: "a", Quantity: 1, PriceMinorUnits: 1000}}, pricingCodes(), 0, 0, "", true)

	assert.Empty(t, p.ChargeLines)
	assert.Equal(t, int64(1090), p.Total)
}
