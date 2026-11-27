package vat_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/vat"
)

func TestSeedFor_Netherlands(t *testing.T) {
	codes := vat.SeedFor("NL", "en")

	require.NotEmpty(t, codes)
	byKey := map[string]vat.Code{}
	for i, c := range codes {
		byKey[c.Key] = c
		assert.Equal(t, i, c.Position, "kept in seed order")
		assert.True(t, c.Active)
		assert.NoError(t, c.Validate(), c.Key)
	}
	high := byKey["sales_high"]
	assert.Equal(t, vat.Sales, high.Kind)
	assert.Equal(t, 2100, high.RateBasisPoints)
	assert.Equal(t, []string{"1a"}, high.Boxes)
	assert.Equal(t, "21% VAT", high.Name)

	assert.Equal(t, []string{"1b"}, byKey["sales_low"].Boxes)
	assert.Equal(t, 900, byKey["sales_low"].RateBasisPoints)
	assert.Equal(t, []string{"3b"}, byKey["sales_eu"].Boxes)
	assert.Equal(t, []string{"3a"}, byKey["sales_export"].Boxes)
	assert.Equal(t, []string{"5b"}, byKey["purchase_high"].Boxes)
	assert.Equal(t, []string{"2a", "5b"}, byKey["purchase_reverse_high"].Boxes)
	assert.Equal(t, []string{"4b", "5b"}, byKey["purchase_eu_high"].Boxes)
	assert.Equal(t, []string{"4a", "5b"}, byKey["purchase_import_high"].Boxes)
	assert.Empty(t, byKey["sales_exempt"].Boxes, "exempt supplies are not on the return")
}

func TestSeedFor_NamesFollowTheShopLanguage(t *testing.T) {
	nl := vat.SeedFor("NL", "nl")
	assert.Equal(t, "21% btw", nl[0].Name)

	pt := vat.SeedFor("NL", "pt-BR")
	assert.Equal(t, "IVA 21%", pt[0].Name)

	assert.Equal(t, "21% VAT", vat.SeedFor("NL", "fr")[0].Name, "English otherwise")
}

func TestSeedFor_OtherCountriesStartEmpty(t *testing.T) {
	assert.Empty(t, vat.SeedFor("DE", "en"))
}

func TestCode_Validate(t *testing.T) {
	ok := vat.Code{Name: "21% VAT", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}}
	require.NoError(t, ok.Validate())

	cases := map[string]struct {
		edit func(*vat.Code)
		want error
	}{
		"no name":       {func(c *vat.Code) { c.Name = " " }, vat.ErrNameRequired},
		"unknown kind":  {func(c *vat.Code) { c.Kind = "other" }, vat.ErrInvalidKind},
		"negative rate": {func(c *vat.Code) { c.RateBasisPoints = -1 }, vat.ErrInvalidRate},
		"rate over 100": {func(c *vat.Code) { c.RateBasisPoints = 10001 }, vat.ErrInvalidRate},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := ok
			tc.edit(&c)
			assert.ErrorIs(t, c.Validate(), tc.want)
		})
	}
}

func TestRateOf_OwnCodeElseTheDefault(t *testing.T) {
	codes := []vat.Code{
		{ID: "high", Kind: vat.Sales, RateBasisPoints: 2100, IsDefault: true},
		{ID: "low", Kind: vat.Sales, RateBasisPoints: 900},
	}
	low, missing := "low", "gone"

	rate, ok := vat.RateOf(codes, &low)
	assert.True(t, ok)
	assert.Equal(t, 900, rate)
	rate, ok = vat.RateOf(codes, nil)
	assert.True(t, ok)
	assert.Equal(t, 2100, rate)
	_, ok = vat.RateOf(codes, &missing)
	assert.False(t, ok)
	_, ok = vat.RateOf(codes[1:], nil)
	assert.False(t, ok, "no default code")
}

func TestSeedFor_TheStandardSalesRateIsTheDefault(t *testing.T) {
	var defaults []string
	for _, c := range vat.SeedFor("NL", "en") {
		if c.IsDefault {
			defaults = append(defaults, c.Key)
		}
	}
	assert.Equal(t, []string{"sales_high"}, defaults)
}
