package lookups_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/lookups"
)

func TestParseVATNumber(t *testing.T) {
	cases := []struct{ in, number, country, local string }{
		{"NL123456782B01", "NL123456782B01", "NL", "123456782B01"},
		{" nl 1234.56782-b01 ", "NL123456782B01", "NL", "123456782B01"},
		{"DE123456789", "DE123456789", "DE", "123456789"},
		// Greece is EL in VIES; GR is how people often write it.
		{"GR123456789", "GR123456789", "EL", "123456789"},
		{"EL123456789", "EL123456789", "EL", "123456789"},
		{"XI123456789", "XI123456789", "XI", "123456789"},
	}
	for _, c := range cases {
		v, err := lookups.ParseVATNumber(c.in)
		require.NoError(t, err, c.in)
		assert.Equal(t, c.number, v.Number, c.in)
		assert.Equal(t, c.country, v.Country, c.in)
		assert.Equal(t, c.local, v.Local, c.in)
	}
}

func TestParseVATNumber_Refuses(t *testing.T) {
	for _, bad := range []string{"", "NL", "N1234", "US123456789", "GB123456789", "NL1", "NL1234567890123456"} {
		_, err := lookups.ParseVATNumber(bad)
		assert.ErrorIs(t, err, lookups.ErrVATNumberInvalid, "%q", bad)
	}
}

func TestNormalizeVATNumber_MatchesTheEUSalesListing(t *testing.T) {
	// The EU sales listing keys customers on this same form.
	assert.Equal(t, "NL123456782B01", lookups.NormalizeVATNumber(" nl-1234.56782 b01"))
}

func TestNewVATCheck_KeepsOnlyAnAnswer(t *testing.T) {
	v, _ := lookups.ParseVATNumber("NL123456782B01")
	c := lookups.NewVATCheck("t1", v, lookups.VIESAnswer{Valid: true, Name: " EXAMPLE SHOP B.V. ", Address: "\nVOORBEELDSTRAAT 1\n1234 AB AMSTERDAM\n"}, now)
	assert.Equal(t, "NL123456782B01", c.VATNumber)
	assert.True(t, c.Valid)
	assert.Equal(t, "EXAMPLE SHOP B.V.", c.Name)
	assert.Equal(t, "VOORBEELDSTRAAT 1\n1234 AB AMSTERDAM", c.Address)
	assert.Equal(t, now, c.CheckedAt)

	// VIES answers "---" when a country does not share the name.
	c = lookups.NewVATCheck("t1", v, lookups.VIESAnswer{Valid: true, Name: "---", Address: "---"}, now)
	assert.Empty(t, c.Name)
	assert.Empty(t, c.Address)

	// An invalid number keeps no name or address.
	c = lookups.NewVATCheck("t1", v, lookups.VIESAnswer{Valid: false, Name: "X", Address: "Y"}, now)
	assert.False(t, c.Valid)
	assert.Empty(t, c.Name)
	assert.Empty(t, c.Address)
}
