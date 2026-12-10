package shipping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/shipping"
)

func mappingFixtures() ([]shipping.CarrierInfo, map[string]integrationsDomain.Provider) {
	carriers := append(shipping.BuiltInCarriers(), shipping.CarrierInfo{Key: "c-snel", Name: "Snel"})
	providers := map[string]integrationsDomain.Provider{
		"conn-mp":                         integrationsDomain.ProviderMyParcel,
		"conn-pnl":                        integrationsDomain.ProviderPostNL,
		string(shipping.ProviderInternal): shipping.ProviderInternal,
	}
	return carriers, providers
}

func TestValidateMapping_Accepts(t *testing.T) {
	carriers, providers := mappingFixtures()

	got, err := shipping.ValidateMapping(shipping.MethodMappingInput{
		ShippingMethod: " flat_rate:3 ", Carrier: shipping.CarrierKeyPostNL, Providers: []string{"conn-pnl", "conn-mp"},
	}, carriers, providers)
	require.NoError(t, err)
	assert.Equal(t, "flat_rate:3", got.ShippingMethod)

	_, err = shipping.ValidateMapping(shipping.MethodMappingInput{
		ShippingMethod: "local", Carrier: "c-snel", Providers: []string{string(shipping.ProviderInternal)},
	}, carriers, providers)
	assert.NoError(t, err)
}

func TestValidateMapping_Rejects(t *testing.T) {
	carriers, providers := mappingFixtures()
	cases := []struct {
		name string
		in   shipping.MethodMappingInput
		want error
	}{
		{"no method", shipping.MethodMappingInput{ShippingMethod: "  ", Carrier: "dpd", Providers: []string{"conn-mp"}}, shipping.ErrMappingMethodRequired},
		{"unknown carrier", shipping.MethodMappingInput{ShippingMethod: "m", Carrier: "fedex", Providers: []string{"conn-mp"}}, shipping.ErrMappingCarrierUnknown},
		{"no providers", shipping.MethodMappingInput{ShippingMethod: "m", Carrier: "dpd"}, shipping.ErrMappingProvidersRequired},
		{"unknown provider", shipping.MethodMappingInput{ShippingMethod: "m", Carrier: "dpd", Providers: []string{"conn-gone"}}, shipping.ErrMappingProviderUnknown},
		{"repeated", shipping.MethodMappingInput{ShippingMethod: "m", Carrier: "postnl", Providers: []string{"conn-mp", "conn-mp"}}, shipping.ErrMappingProviderRepeated},
		{"cant ship", shipping.MethodMappingInput{ShippingMethod: "m", Carrier: "dpd", Providers: []string{"conn-mp", "conn-pnl"}}, shipping.ErrMappingProviderCantShip},
		{"own via carrier api", shipping.MethodMappingInput{ShippingMethod: "m", Carrier: "own", Providers: []string{"conn-mp"}}, shipping.ErrMappingProviderCantShip},
	}
	for _, c := range cases {
		_, err := shipping.ValidateMapping(c.in, carriers, providers)
		assert.ErrorIs(t, err, c.want, c.name)
	}
}

func TestMethodMapping_SuggestedProvider(t *testing.T) {
	m := shipping.MethodMapping{Providers: []string{"conn-pnl", "conn-mp"}}

	assert.Equal(t, "conn-pnl", m.SuggestedProvider(nil))
	assert.Equal(t, "conn-mp", m.SuggestedProvider([]string{"conn-pnl"}))
	assert.Equal(t, "", m.SuggestedProvider([]string{"conn-pnl", "conn-mp"}))
}

func TestOwnDeliveryMethods(t *testing.T) {
	mappings := []shipping.MethodMapping{
		{ShippingMethod: "cb_frozen_delivery", Carrier: "own", Providers: []string{"internal"}},
		{ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"conn-pnl"}},
		{ShippingMethod: "local_van", Carrier: "c-snel", Providers: []string{"internal"}},
	}

	assert.Equal(t, []string{"cb_frozen_delivery", "local_van"}, shipping.OwnDeliveryMethods(mappings, nil))
	assert.Equal(t, []string{}, shipping.OwnDeliveryMethods(mappings, []string{"internal"}), "internal turned off: nothing is own delivery")
	assert.Equal(t, []string{}, shipping.OwnDeliveryMethods(nil, nil))
}

func TestSuggest(t *testing.T) {
	assert.Equal(t, shipping.Suggestion{}, shipping.Suggest(nil, nil), "not mapped")

	dhl := shipping.Suggest(&shipping.MethodMapping{Carrier: "dhl", Providers: []string{"conn-pnl", "conn-mp"}}, []string{"conn-pnl"})
	assert.True(t, dhl.Mapped)
	assert.Equal(t, "conn-mp", dhl.ProviderID)
	require.NotNil(t, dhl.CarrierID)
	assert.Equal(t, shipping.CarrierDHLForYou, *dhl.CarrierID)

	own := shipping.Suggest(&shipping.MethodMapping{Carrier: "own", Providers: []string{"internal"}}, nil)
	assert.Equal(t, "internal", own.ProviderID)
	assert.Nil(t, own.CarrierID)

	allOff := shipping.Suggest(&shipping.MethodMapping{Carrier: "postnl", Providers: []string{"conn-pnl"}}, []string{"conn-pnl"})
	assert.True(t, allOff.Mapped)
	assert.Empty(t, allOff.ProviderID)
}
