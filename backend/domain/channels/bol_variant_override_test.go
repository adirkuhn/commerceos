package channels_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/channels"
)

func sp(s string) *string { return &s }
func ip(i int64) *int64   { return &i }

func TestBolOverrideForVariant(t *testing.T) {
	product := &channels.BolProductOverride{EANOverride: sp("8712345678906"), NameOverride: sp("Carne Seca"),
		CustomPriceMinorUnits: ip(1999), ReferenceOverride: sp("REF"), GPCCode: sp("10000123")}

	t.Run("a single product keeps its own EAN override", func(t *testing.T) {
		got := channels.BolOverrideForVariant(product, nil, false)
		assert.Equal(t, "8712345678906", *got.EANOverride)
	})
	t.Run("several variants never share the product's EAN override", func(t *testing.T) {
		got := channels.BolOverrideForVariant(product, nil, true)
		assert.Nil(t, got.EANOverride)
		assert.Equal(t, "Carne Seca", *got.NameOverride, "the rest still follows the product")
		assert.Equal(t, "10000123", *got.GPCCode)
		assert.NotNil(t, product.EANOverride, "the product's own settings are left alone")
	})
	t.Run("the variant's own values win", func(t *testing.T) {
		v := &channels.BolVariantOverride{EANOverride: sp("4006381333931"), NameOverride: sp("Carne Seca 500 g"),
			CustomPriceMinorUnits: ip(2499), ReferenceOverride: sp("REF-500")}
		got := channels.BolOverrideForVariant(product, v, true)
		assert.Equal(t, "4006381333931", *got.EANOverride)
		assert.Equal(t, "Carne Seca 500 g", *got.NameOverride)
		assert.Equal(t, int64(2499), *got.CustomPriceMinorUnits)
		assert.Equal(t, "REF-500", *got.ReferenceOverride)
	})
	t.Run("a variant override without product settings", func(t *testing.T) {
		got := channels.BolOverrideForVariant(nil, &channels.BolVariantOverride{EANOverride: sp("4006381333931")}, true)
		assert.Equal(t, "4006381333931", *got.EANOverride)
	})
	t.Run("nothing at all", func(t *testing.T) {
		assert.Nil(t, channels.BolOverrideForVariant(nil, nil, true))
	})
}

func TestBolVariantOverride_NormalizedEmptyValidate(t *testing.T) {
	v := channels.BolVariantOverride{EANOverride: sp("  "), NameOverride: sp(" Carne Seca "), ReferenceOverride: sp("")}.Normalized()
	assert.Nil(t, v.EANOverride)
	assert.Nil(t, v.ReferenceOverride)
	assert.Equal(t, "Carne Seca", *v.NameOverride)
	assert.False(t, v.Empty())
	assert.True(t, channels.BolVariantOverride{NameOverride: sp(" ")}.Normalized().Empty())

	long := make([]rune, 101)
	for i := range long {
		long[i] = 'x'
	}
	assert.ErrorIs(t, channels.BolVariantOverride{ReferenceOverride: sp(string(long))}.Validate(), channels.ErrBolReferenceTooLong)
	assert.ErrorIs(t, channels.BolVariantOverride{CustomPriceMinorUnits: ip(0)}.Validate(), channels.ErrBolInvalidCustomPrice)
	assert.NoError(t, channels.BolVariantOverride{CustomPriceMinorUnits: ip(1)}.Validate())
}
