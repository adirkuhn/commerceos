package suppliers_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/suppliers"
)

func TestDetails_Normalized(t *testing.T) {
	in := suppliers.Details{
		Address1: " Hoofdstraat 1 ", Address2: " ", Postcode: " 1234 ab ", City: " Utrecht ",
		VATNumber: " nl 1234.5678.2b01 ", KVKNumber: " 12345678 ", IBAN: "nl91 abna 0417 1643 00", BIC: " abnanl2a ",
	}

	assert.Equal(t, suppliers.Details{
		Address1: "Hoofdstraat 1", Postcode: "1234 ab", City: "Utrecht",
		VATNumber: "NL123456782B01", KVKNumber: "12345678", IBAN: "NL91ABNA0417164300", BIC: "ABNANL2A",
	}, in.Normalized())
}

func TestDetails_Validate(t *testing.T) {
	require.NoError(t, suppliers.Details{}.Validate(), "all optional")
	require.NoError(t, suppliers.Details{IBAN: "NL91ABNA0417164300", BIC: "ABNANL2A"}.Validate())
	assert.ErrorIs(t, suppliers.Details{IBAN: "NL92ABNA0417164300"}.Validate(), suppliers.ErrInvalidIBAN)
	assert.ErrorIs(t, suppliers.Details{BIC: "ABNA"}.Validate(), suppliers.ErrInvalidBIC)
}
