package vat_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/vat"
)

func ptr(s string) *string { return &s }

// shopCodes are the Dutch seed (OSS included) with sales_low as the
// default, plus a box-less 9% code an old Woo sync left behind.
func shopCodes() []vat.Code {
	cs := codes()
	for i := range cs {
		cs[i].IsDefault = cs[i].Key == "sales_low"
	}
	return append(cs, vat.Code{ID: "woo-standard", Name: "Standard", Kind: vat.Sales, RateBasisPoints: 900,
		Boxes: []string{}, Active: true, Position: 999})
}

func resolve(t *testing.T, cs []vat.Code, l vat.SoldLine) string {
	t.Helper()
	id, ok := vat.NewSalesCodes(cs).For(l)
	require.True(t, ok, "a code is found")
	return id
}

func TestSalesCodes_rateCharged_picksTheCodedHomeCode(t *testing.T) {
	cs := shopCodes()
	assert.Equal(t, "sales_high", resolve(t, cs, vat.SoldLine{Net: 1000, Tax: 210, Quantity: 1, TaxKnown: true}))
	assert.Equal(t, "sales_low", resolve(t, cs, vat.SoldLine{Net: 1000, Tax: 90, Quantity: 1, TaxKnown: true}))
	assert.Equal(t, "sales_zero", resolve(t, cs, vat.SoldLine{Net: 1000, Tax: 0, Quantity: 1, TaxKnown: true}),
		"0%: the coded sales_zero, not reverse charge, export or exempt")
}

func TestSalesCodes_centRoundingOnSmallAmounts(t *testing.T) {
	cs := shopCodes()
	// €0.44 + 9% sold at €0.49: the tax shows as €0.05, 11.4%.
	assert.Equal(t, "sales_low", resolve(t, cs, vat.SoldLine{Net: 44, Tax: 5, Quantity: 1, TaxKnown: true}))
	// The same rounding on each of three units.
	assert.Equal(t, "sales_low", resolve(t, cs, vat.SoldLine{Net: 132, Tax: 15, Quantity: 3, TaxKnown: true}))
	// €0.05 at 21%: 1 cent either way.
	assert.Equal(t, "sales_high", resolve(t, cs, vat.SoldLine{Net: 5, Tax: 1, Quantity: 1, TaxKnown: true}))
}

func TestSalesCodes_aRateTheShopHasNoCodeFor_findsNone(t *testing.T) {
	cs := shopCodes()
	// 19% on €100: 2 euros off 21%, far beyond rounding.
	_, ok := vat.NewSalesCodes(cs).For(vat.SoldLine{Net: 10000, Tax: 1900, Quantity: 1, TaxKnown: true})
	assert.False(t, ok, "an OSS code is never picked by rate alone")
	_, ok = vat.NewSalesCodes(cs).For(vat.SoldLine{Net: 10000, Tax: 600, Quantity: 1, TaxKnown: true})
	assert.False(t, ok)
}

func TestSalesCodes_classLinkWinsWhenItFitsTheRateCharged(t *testing.T) {
	cs := shopCodes()
	got := resolve(t, cs, vat.SoldLine{Net: 1000, Tax: 0, Quantity: 1, TaxKnown: true, ClassCodeID: ptr("sales_exempt")})
	assert.Equal(t, "sales_exempt", got, "the link tells exempt from zero-rated, the rate cannot")
	got = resolve(t, cs, vat.SoldLine{Net: 1000, Tax: 90, Quantity: 1, TaxKnown: true, ClassCodeID: ptr("sales_high")})
	assert.Equal(t, "sales_low", got, "a link that does not fit what was charged is passed over")
}

func TestSalesCodes_productCodeWhenItFitsTheRateCharged(t *testing.T) {
	cs := shopCodes()
	got := resolve(t, cs, vat.SoldLine{Net: 1000, Tax: 0, Quantity: 1, TaxKnown: true, ProductCodeID: ptr("sales_export")})
	assert.Equal(t, "sales_export", got)
	got = resolve(t, cs, vat.SoldLine{Net: 1000, Tax: 210, Quantity: 1, TaxKnown: true, ProductCodeID: ptr("sales_low")})
	assert.Equal(t, "sales_high", got)
}

func TestSalesCodes_zeroLine_productCodeElseDefault(t *testing.T) {
	cs := shopCodes()
	assert.Equal(t, "sales_high", resolve(t, cs, vat.SoldLine{Quantity: 1, TaxKnown: true, ProductCodeID: ptr("sales_high")}))
	assert.Equal(t, "sales_low", resolve(t, cs, vat.SoldLine{Quantity: 1, TaxKnown: true}), "the default")
	assert.Equal(t, "sales_low", resolve(t, cs, vat.SoldLine{Quantity: 1, TaxKnown: true, ProductCodeID: ptr("gone")}),
		"a code the shop no longer has falls back to the default")
}

func TestSalesCodes_taxNotKnown_productCodeElseClassElseDefault(t *testing.T) {
	cs := shopCodes()
	assert.Equal(t, "sales_high", resolve(t, cs, vat.SoldLine{Net: 1000, Quantity: 1, ProductCodeID: ptr("sales_high")}))
	assert.Equal(t, "sales_zero", resolve(t, cs, vat.SoldLine{Net: 1000, Quantity: 1, ClassCodeID: ptr("sales_zero")}))
	assert.Equal(t, "sales_low", resolve(t, cs, vat.SoldLine{Net: 1000, Quantity: 1}))
}

func TestSalesCodes_noDefault_zeroLineFindsNone(t *testing.T) {
	cs := codes()
	for i := range cs {
		cs[i].IsDefault = false
	}
	_, ok := vat.NewSalesCodes(cs).For(vat.SoldLine{Quantity: 1, TaxKnown: true})
	assert.False(t, ok)
}

func TestSalesCodes_inactiveAndPurchaseCodesAreNeverPicked(t *testing.T) {
	cs := shopCodes()
	for i := range cs {
		if cs[i].Key == "sales_high" {
			cs[i].Active = false
		}
	}
	_, ok := vat.NewSalesCodes(cs).For(vat.SoldLine{Net: 1000, Tax: 210, Quantity: 1, TaxKnown: true})
	assert.False(t, ok, "purchase_high is 21% too, but not a sales code")
}

func TestSalesCodes_boxlessCodeOnlyWhenNoCodedOneHasTheRate(t *testing.T) {
	only := []vat.Code{{ID: "woo-standard", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{}, Active: true}}
	assert.Equal(t, "woo-standard", resolve(t, only, vat.SoldLine{Net: 1000, Tax: 90, Quantity: 1, TaxKnown: true}))
}

func TestSalesCodes_Uses(t *testing.T) {
	assert.False(t, vat.NewSalesCodes(nil).Uses(), "a shop without VAT codes")
	assert.True(t, vat.NewSalesCodes(shopCodes()).Uses())
}

func TestSalesCodes_AtRate(t *testing.T) {
	cs := shopCodes()
	c, ok := vat.NewSalesCodes(cs).AtRate(900)
	require.True(t, ok)
	assert.Equal(t, "sales_low", c.ID, "the coded code before the box-less one")
	_, ok = vat.NewSalesCodes(cs).AtRate(600)
	assert.False(t, ok)
}

func TestCharges_tolerance(t *testing.T) {
	assert.True(t, vat.Charges(900, 44, 5, 1), "1.04 cent off: one rounded gross, net and tax")
	assert.False(t, vat.Charges(900, 44, 6, 1), "2.04 cents off")
	assert.True(t, vat.Charges(2100, 100000, 21001, 1))
	assert.False(t, vat.Charges(2100, 100000, 21002, 1))
	assert.True(t, vat.Charges(900, 440, 50, 10), "ten units each rounded")
}

func TestSalesCodes_UntaxedLine(t *testing.T) {
	sc := vat.NewSalesCodes(shopCodes())
	pick := func(l vat.SoldLine) (string, int) {
		t.Helper()
		c, ok := sc.ForUntaxed(l)
		require.True(t, ok)
		return c.ID, c.RateBasisPoints
	}
	l := vat.SoldLine{Net: 299, Quantity: 1, TaxKnown: true}
	require.True(t, l.Untaxed())

	l.ProductCodeID = ptr("sales_low")
	id, rate := pick(l)
	assert.Equal(t, "sales_low", id, "the product's code")
	assert.Equal(t, 900, rate)

	l.ProductCodeID = ptr("sales_zero")
	id, _ = pick(l)
	assert.Equal(t, "sales_zero", id, "a product coded 0% keeps it")

	l.ProductCodeID = nil
	id, _ = pick(l)
	assert.Equal(t, "sales_low", id, "no product code: the shop's default")

	for name, other := range map[string]vat.SoldLine{
		"charged VAT":    {Net: 274, Tax: 25, Quantity: 1, TaxKnown: true},
		"nothing priced": {Quantity: 1, TaxKnown: true},
		"a refund":       {Net: -299, Quantity: 1, TaxKnown: true},
		"tax not known":  {Net: 299, Quantity: 1},
	} {
		assert.False(t, other.Untaxed(), name)
	}
}

func TestSalesCodes_UntaxedLine_noDefault(t *testing.T) {
	cs := codes()
	for i := range cs {
		cs[i].IsDefault = false
	}
	_, ok := vat.NewSalesCodes(cs).ForUntaxed(vat.SoldLine{Net: 299, Quantity: 1, TaxKnown: true})
	assert.False(t, ok)
}

// €0.05 at 9%: the VAT rounds to €0.00, which looks like 0%. The line's
// own 9% code (its tax class, else its product's) fits what was charged
// within rounding, so it stays 9%, not sales_zero (#177).
func TestSalesCodes_fiveCentsAt9PercentKeepsItsCode(t *testing.T) {
	cs := shopCodes()
	five := vat.SoldLine{Net: 5, Tax: 0, Quantity: 1, TaxKnown: true}
	withClass, withProduct := five, five
	withClass.ClassCodeID, withProduct.ProductCodeID = ptr("sales_low"), ptr("sales_low")
	assert.Equal(t, "sales_low", resolve(t, cs, withClass))
	assert.Equal(t, "sales_low", resolve(t, cs, withProduct))
}
