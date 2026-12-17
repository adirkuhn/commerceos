package parties_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/parties"
)

func TestNormVAT(t *testing.T) {
	assert.Equal(t, "NL123456782B01", parties.NormVAT(" nl 1234.5678-2b01 "))
	for _, junk := range []string{"", " ", "n/a", "-", "0", "123", "ABCDEFGHIJ"} {
		assert.Empty(t, parties.NormVAT(junk), junk)
	}
}

func TestNormKVK(t *testing.T) {
	assert.Equal(t, "12345678", parties.NormKVK("1234 5678"))
	assert.Equal(t, "12345678", parties.NormKVK("12.34.56.78"))
	for _, junk := range []string{"", "1234", "00000000", "kvk", "1234567A"} {
		assert.Empty(t, parties.NormKVK(junk), junk)
	}
}

func TestNormIBAN(t *testing.T) {
	assert.Equal(t, "NL91ABNA0417164300", parties.NormIBAN("nl91 abna 0417 1643 00"))
	assert.Empty(t, parties.NormIBAN("NL92ABNA0417164300"), "a wrong checksum is no IBAN")
	assert.Empty(t, parties.NormIBAN(""))
}

func TestNormEmail(t *testing.T) {
	assert.Equal(t, "jan@voorbeeld.nl", parties.NormEmail(" Jan@Voorbeeld.NL "))
	assert.Equal(t, "info@bakkerij-voorbeeld.nl", parties.NormEmail("info@bakkerij-voorbeeld.nl"), "a company's own info@ is its address")
	for _, junk := range []string{
		"", "no email", "@voorbeeld.nl", "jan@", "jan@localhost",
		"noreply@voorbeeld.nl", "no-reply@voorbeeld.nl", "donotreply@voorbeeld.nl",
		"test@voorbeeld.nl", "none@voorbeeld.nl", "geen@voorbeeld.nl", "onbekend@voorbeeld.nl",
		"a@shop.invalid", "a@shop.test", "a@shop.local",
		"klant@bol.com", "x123@marketplace.amazon.de", "orders@amazon.com", "buyer@members.ebay.com", "a@etsy.com",
	} {
		assert.Empty(t, parties.NormEmail(junk), junk)
	}
}

func TestNormName(t *testing.T) {
	assert.Equal(t, "bakkerij voorbeeld", parties.NormName("Bakkerij Voorbeeld B.V."))
	assert.Equal(t, "bakkerij voorbeeld", parties.NormName("  bakkerij   voorbeeld, bv"))
	assert.Equal(t, "cafe noord", parties.NormName("Café Noord VOF"))
	assert.Empty(t, parties.NormName("ab"), "too short to tell parties apart")
}

func TestNormPostcode(t *testing.T) {
	assert.Equal(t, "1234AB", parties.NormPostcode(" 1234 ab "))
	assert.Empty(t, parties.NormPostcode("1"))
}

func TestSameCompany_ignores_case_spaces_punctuation_and_legal_form(t *testing.T) {
	for _, c := range []struct{ a, b string }{
		{"Example Supplies B.V.", "example supplies bv"},
		{"Example Supplies BV", "Example Supplies"},
		{"EXAMPLE-SUPPLIES Ltd", "Example Supplies"},
		{"Example  Supplies, B.V.", "ExampleSupplies"},
		{"Café Voorbeeld", "Cafe Voorbeeld B.V."},
	} {
		assert.True(t, parties.SameCompany(c.a, c.b), "%q and %q", c.a, c.b)
	}
}

func TestSameCompany_not_for_another_name_or_none(t *testing.T) {
	for _, c := range []struct{ a, b string }{
		{"Example Supplies B.V.", "Example Shop B.V."},
		{"Example Supplies", ""},
		{"", ""},
		{"BV", "B.V."},
	} {
		assert.False(t, parties.SameCompany(c.a, c.b), "%q and %q", c.a, c.b)
	}
}
