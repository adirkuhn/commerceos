package shipping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

func TestMappedOwnDeliveryMethods(t *testing.T) {
	mappings := &fakeMappings{list: []shippingDomain.MethodMapping{
		{ShippingMethod: "local_van", Carrier: "own", Providers: []string{"internal"}},
		{ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"pn"}},
		{ShippingMethod: "cb_frozen_delivery", Carrier: "own", Providers: []string{"internal"}},
	}}

	uc := appshipping.NewMappedOwnDeliveryMethods(newMockGormDB(t, 1), mappings, &fakeShippingPreferencesRepo{})
	got, err := uc.OwnDeliveryMethods(adminCtx())
	require.NoError(t, err)
	assert.Equal(t, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery", "local_van"}, got)

	off := &fakeShippingPreferencesRepo{prefs: &shippingDomain.ShippingPreferences{DisabledProviders: []string{"internal"}}}
	uc = appshipping.NewMappedOwnDeliveryMethods(newMockGormDB(t, 1), mappings, off)
	got, err = uc.OwnDeliveryMethods(adminCtx())
	require.NoError(t, err)
	assert.Empty(t, got)
}
