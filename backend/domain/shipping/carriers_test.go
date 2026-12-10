package shipping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/shipping"
)

func TestBuiltInCarriers(t *testing.T) {
	var keys []shipping.CarrierKey
	for _, c := range shipping.BuiltInCarriers() {
		assert.True(t, c.BuiltIn)
		keys = append(keys, c.Key)
	}
	assert.Equal(t, []shipping.CarrierKey{"postnl", "dpd", "dhl", "gls", "ups", "bpost", "own"}, keys)
	assert.True(t, shipping.IsBuiltInCarrier("dpd"))
	assert.False(t, shipping.IsBuiltInCarrier("8f1e6a2c-0000-0000-0000-000000000001"))
}

func TestNormalizeCarrierName(t *testing.T) {
	taken := []shipping.CarrierInfo{{Key: "c-1", Name: "Snel Koeriers"}}

	name, err := shipping.NormalizeCarrierName("  Fietskoerier Utrecht ", taken)
	require.NoError(t, err)
	assert.Equal(t, "Fietskoerier Utrecht", name)

	_, err = shipping.NormalizeCarrierName("   ", taken)
	assert.ErrorIs(t, err, shipping.ErrCarrierNameRequired)
	_, err = shipping.NormalizeCarrierName("snel koeriers", taken)
	assert.ErrorIs(t, err, shipping.ErrCarrierNameTaken)
	_, err = shipping.NormalizeCarrierName("POSTNL", taken)
	assert.ErrorIs(t, err, shipping.ErrCarrierNameTaken)
}

func TestProviderShipsCarrier(t *testing.T) {
	cases := []struct {
		provider integrationsDomain.Provider
		key      shipping.CarrierKey
		want     bool
	}{
		{integrationsDomain.ProviderMyParcel, shipping.CarrierKeyDPD, true},
		{integrationsDomain.ProviderMyParcel, shipping.CarrierKeyGLS, false},
		{integrationsDomain.ProviderMyParcel, shipping.CarrierKeyOwn, false},
		{integrationsDomain.ProviderPostNL, shipping.CarrierKeyPostNL, true},
		{integrationsDomain.ProviderPostNL, shipping.CarrierKeyDHL, false},
		{shipping.ProviderInternal, shipping.CarrierKeyOwn, true},
		{shipping.ProviderInternal, "c-custom-id", true},
		{shipping.ProviderInternal, shipping.CarrierKeyPostNL, false},
		{integrationsDomain.ProviderMyParcel, "c-custom-id", false},
		{integrationsDomain.ProviderWooCommerce, shipping.CarrierKeyPostNL, false},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, shipping.ProviderShipsCarrier(c.provider, c.key), "%s ships %s", c.provider, c.key)
	}
}

func TestCarrierIDFor(t *testing.T) {
	id, ok := shipping.CarrierIDFor(shipping.CarrierKeyDHL)
	assert.True(t, ok)
	assert.Equal(t, shipping.CarrierDHLForYou, id)
	_, ok = shipping.CarrierIDFor(shipping.CarrierKeyOwn)
	assert.False(t, ok)
}
