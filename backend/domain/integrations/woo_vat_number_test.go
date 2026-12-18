package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

func TestWooVATNumber_firstConfiguredKeyWithAValueWins(t *testing.T) {
	meta := []integrations.WooMetaData{
		{Key: "_vat_number", Value: "XX000000001"},
		{Key: "_billing_vat_number", Value: "  XX000000002 "},
	}

	got := integrations.WooVATNumber(meta, []string{"_billing_vat_number", "_vat_number"})

	assert.Equal(t, "XX000000002", got, "the key order decides, not the meta order; the value is trimmed")
}

func TestWooVATNumber_blankValuesAndUnlistedKeysAreSkipped(t *testing.T) {
	meta := []integrations.WooMetaData{
		{Key: "_billing_vat_number", Value: "   "},
		{Key: "some_other_field", Value: "XX999999999"},
		{Key: "_vat_number", Value: "XX000000003"},
	}

	assert.Equal(t, "XX000000003", integrations.WooVATNumber(meta, []string{"_billing_vat_number", "_vat_number"}))
	assert.Empty(t, integrations.WooVATNumber(meta, []string{"_billing_vat_number"}))
	assert.Empty(t, integrations.WooVATNumber(nil, integrations.DefaultWooVATNumberMetaKeys))
}

func TestConnection_wooVATNumberMetaKeysFallBackToTheDefaults(t *testing.T) {
	assert.Equal(t, integrations.DefaultWooVATNumberMetaKeys, integrations.Connection{}.VATNumberMetaKeys())

	own := integrations.Connection{WooVATNumberMetaKeys: []string{"_my_vat"}}
	assert.Equal(t, []string{"_my_vat"}, own.VATNumberMetaKeys())
}

func TestDefaultWooVATNumberMetaKeys_coverTheCommonPlugins(t *testing.T) {
	for _, key := range []string{"_billing_vat_number", "_vat_number", "vat_number", "_billing_eu_vat_number", "billing_vat", "_billing_vat_id"} {
		assert.Contains(t, integrations.DefaultWooVATNumberMetaKeys, key)
	}
}

func TestNormalizeWooVATNumberMetaKeys(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"trims, drops blanks and repeats", []string{" _my_vat ", "", "_my_vat", "vat_id"}, []string{"_my_vat", "vat_id"}},
		{"nothing left means the defaults", []string{" ", ""}, nil},
		{"no list means the defaults", nil, nil},
		{"the defaults themselves are stored as the defaults", append([]string(nil), integrations.DefaultWooVATNumberMetaKeys...), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, integrations.NormalizeWooVATNumberMetaKeys(c.in))
		})
	}
}

// A VAT number is taken normalised however the buyer typed it; what is no
// VAT number (n/a, a dash) is none.
func TestWooVATNumber_isNormalised(t *testing.T) {
	keys := []string{"_billing_vat_number"}
	assert.Equal(t, "NL123456789B01", integrations.WooVATNumber([]integrations.WooMetaData{{Key: keys[0], Value: " nl 1234.56.789.b01 "}}, keys))
	assert.Empty(t, integrations.WooVATNumber([]integrations.WooMetaData{{Key: keys[0], Value: "n/a"}}, keys))
	assert.Empty(t, integrations.WooVATNumber([]integrations.WooMetaData{{Key: keys[0], Value: "-"}}, keys))
}
