package shipping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

func newMappingsUC(t *testing.T, txs int, mappings *fakeMappings, outbox *eventrecordtest.Outbox) *appshipping.MethodMappingsUseCase {
	carriers := &fakeCustomCarriers{list: []shippingDomain.CustomCarrier{{ID: "c-snel", Name: "Snel"}}}
	return appshipping.NewMethodMappingsUseCase(newMockGormDB(t, txs), mappings, carriers, connRepoWith(oldMyParcel, newPostNL, bolConn), shippingProviders{}, &fakeShippingPreferencesRepo{prefs: &shippingDomain.ShippingPreferences{DisabledProviders: []string{"pn"}}}, outbox, fixedNow)
}

func TestMethodMappings_Create(t *testing.T) {
	mappings := &fakeMappings{}
	outbox := &eventrecordtest.Outbox{}
	uc := newMappingsUC(t, 1, mappings, outbox)

	m, err := uc.Create(adminCtx(), shippingDomain.MethodMappingInput{ShippingMethod: " flat_rate ", Carrier: "postnl", Providers: []string{"pn", "mp"}})

	require.NoError(t, err)
	assert.Equal(t, "flat_rate", m.ShippingMethod)
	assert.Equal(t, []string{"pn", "mp"}, mappings.created.Providers)
	assert.Equal(t, "tenant-1", mappings.created.TenantID)
	assert.Equal(t, []string{"shipping.method_mapping.created"}, outbox.Subjects())
}

func TestMethodMappings_CreateOwnCarrierThroughInternal(t *testing.T) {
	uc := newMappingsUC(t, 1, &fakeMappings{}, &eventrecordtest.Outbox{})

	_, err := uc.Create(adminCtx(), shippingDomain.MethodMappingInput{ShippingMethod: "local", Carrier: "c-snel", Providers: []string{"internal"}})

	assert.NoError(t, err)
}

func TestMethodMappings_CreateRefuses(t *testing.T) {
	cases := []struct {
		name string
		in   shippingDomain.MethodMappingInput
		want error
	}{
		{"method taken", shippingDomain.MethodMappingInput{ShippingMethod: "flat_rate", Carrier: "dpd", Providers: []string{"mp"}}, shippingDomain.ErrMappingMethodTaken},
		{"a Bol connection ships nothing", shippingDomain.MethodMappingInput{ShippingMethod: "x", Carrier: "postnl", Providers: []string{"bol"}}, shippingDomain.ErrMappingProviderUnknown},
		{"PostNL can't ship DPD", shippingDomain.MethodMappingInput{ShippingMethod: "x", Carrier: "dpd", Providers: []string{"pn"}}, shippingDomain.ErrMappingProviderCantShip},
		{"unknown carrier", shippingDomain.MethodMappingInput{ShippingMethod: "x", Carrier: "c-gone", Providers: []string{"internal"}}, shippingDomain.ErrMappingCarrierUnknown},
	}
	for _, c := range cases {
		mappings := &fakeMappings{list: []shippingDomain.MethodMapping{{ID: "m-1", ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"mp"}}}}
		uc := newMappingsUC(t, 1, mappings, &eventrecordtest.Outbox{})
		_, err := uc.Create(adminCtx(), c.in)
		assert.ErrorIs(t, err, c.want, c.name)
		assert.Nil(t, mappings.created, c.name)
	}
}

func TestMethodMappings_UpdateRecordsChanges(t *testing.T) {
	mappings := &fakeMappings{list: []shippingDomain.MethodMapping{{ID: "m-1", ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"mp"}}}}
	outbox := &eventrecordtest.Outbox{}
	uc := newMappingsUC(t, 1, mappings, outbox)

	m, err := uc.Update(adminCtx(), "m-1", shippingDomain.MethodMappingInput{ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"pn", "mp"}})

	require.NoError(t, err)
	assert.Equal(t, []string{"pn", "mp"}, m.Providers)
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "shipping.method_mapping.updated", ev.Subject)
	assert.Contains(t, ev.Changes(), "providers")
	assert.NotContains(t, ev.Changes(), "carrier")
}

func TestMethodMappings_UpdateRefusesAnotherMappingsMethod(t *testing.T) {
	mappings := &fakeMappings{list: []shippingDomain.MethodMapping{
		{ID: "m-1", ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"mp"}},
		{ID: "m-2", ShippingMethod: "express", Carrier: "dpd", Providers: []string{"mp"}},
	}}
	uc := newMappingsUC(t, 1, mappings, &eventrecordtest.Outbox{})

	_, err := uc.Update(adminCtx(), "m-2", shippingDomain.MethodMappingInput{ShippingMethod: "flat_rate", Carrier: "dpd", Providers: []string{"mp"}})

	assert.ErrorIs(t, err, shippingDomain.ErrMappingMethodTaken)
}

func TestMethodMappings_DeleteRecordsMethod(t *testing.T) {
	mappings := &fakeMappings{list: []shippingDomain.MethodMapping{{ID: "m-1", ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"mp"}}}}
	outbox := &eventrecordtest.Outbox{}
	uc := newMappingsUC(t, 1, mappings, outbox)

	require.NoError(t, uc.Delete(adminCtx(), "m-1"))
	assert.Equal(t, "m-1", mappings.deleted)
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "shipping.method_mapping.deleted", ev.Subject)
}

func TestMethodMappings_OnlyAdminsChangeThem(t *testing.T) {
	uc := newMappingsUC(t, 0, &fakeMappings{}, &eventrecordtest.Outbox{})
	in := shippingDomain.MethodMappingInput{ShippingMethod: "x", Carrier: "postnl", Providers: []string{"mp"}}

	_, err := uc.Create(userCtx(), in)
	assert.ErrorIs(t, err, shippingDomain.ErrShippingConfigForbidden)
	_, err = uc.Update(userCtx(), "m-1", in)
	assert.ErrorIs(t, err, shippingDomain.ErrShippingConfigForbidden)
	assert.ErrorIs(t, uc.Delete(userCtx(), "m-1"), shippingDomain.ErrShippingConfigForbidden)
}

func TestShippingProviders_ListsConnectionsThenInternalWithEnabledState(t *testing.T) {
	prefs := &fakeShippingPreferencesRepo{prefs: &shippingDomain.ShippingPreferences{DisabledProviders: []string{"pn"}}}
	uc := appshipping.NewShippingProvidersUseCase(newMockGormDB(t, 1), connRepoWith(newPostNL, bolConn, oldMyParcel), shippingProviders{}, prefs, &eventrecordtest.Outbox{}, fixedNow)

	got, err := uc.List(userCtx())

	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, "mp", got[0].ID)
	assert.True(t, got[0].Enabled)
	assert.Contains(t, got[0].Carriers, shippingDomain.CarrierKeyDPD)
	assert.Equal(t, "pn", got[1].ID)
	assert.False(t, got[1].Enabled)
	assert.Equal(t, []shippingDomain.CarrierKey{shippingDomain.CarrierKeyPostNL}, got[1].Carriers)
	assert.Equal(t, "internal", got[2].ID)
	assert.Equal(t, []shippingDomain.CarrierKey{shippingDomain.CarrierKeyOwn}, got[2].Carriers)
}

func TestShippingProviders_SetEnabledKeepsOtherPreferences(t *testing.T) {
	picked := "mp"
	prefs := &fakeShippingPreferencesRepo{prefs: &shippingDomain.ShippingPreferences{DefaultConnectionID: &picked}}
	outbox := &eventrecordtest.Outbox{}
	uc := appshipping.NewShippingProvidersUseCase(newMockGormDB(t, 1), connRepoWith(oldMyParcel), shippingProviders{}, prefs, outbox, fixedNow)

	require.NoError(t, uc.SetEnabled(adminCtx(), "internal", false))

	assert.Equal(t, []string{"internal"}, prefs.upserted.DisabledProviders)
	assert.Equal(t, &picked, prefs.upserted.DefaultConnectionID, "the default connection is kept")
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Contains(t, ev.Changes(), "disabled_providers")
}

func TestShippingProviders_SetEnabledBackOn(t *testing.T) {
	prefs := &fakeShippingPreferencesRepo{prefs: &shippingDomain.ShippingPreferences{DisabledProviders: []string{"mp", "internal"}}}
	uc := appshipping.NewShippingProvidersUseCase(newMockGormDB(t, 1), connRepoWith(oldMyParcel), shippingProviders{}, prefs, &eventrecordtest.Outbox{}, fixedNow)

	require.NoError(t, uc.SetEnabled(adminCtx(), "mp", true))

	assert.Equal(t, []string{"internal"}, prefs.upserted.DisabledProviders)
}

func TestShippingProviders_SetEnabledNoChangeRecordsNothing(t *testing.T) {
	prefs := &fakeShippingPreferencesRepo{}
	outbox := &eventrecordtest.Outbox{}
	uc := appshipping.NewShippingProvidersUseCase(newMockGormDB(t, 1), connRepoWith(oldMyParcel), shippingProviders{}, prefs, outbox, fixedNow)

	require.NoError(t, uc.SetEnabled(adminCtx(), "mp", true))

	assert.Nil(t, prefs.upserted)
	assert.Empty(t, outbox.Subjects())
}

func TestShippingProviders_SetEnabledRefuses(t *testing.T) {
	uc := appshipping.NewShippingProvidersUseCase(newMockGormDB(t, 1), connRepoWith(oldMyParcel, bolConn), shippingProviders{}, &fakeShippingPreferencesRepo{}, &eventrecordtest.Outbox{}, fixedNow)

	assert.ErrorIs(t, uc.SetEnabled(adminCtx(), "bol", false), shippingDomain.ErrMappingProviderUnknown)
	assert.ErrorIs(t, uc.SetEnabled(userCtx(), "mp", false), shippingDomain.ErrShippingConfigForbidden)
}

func TestMethodMappings_Suggest(t *testing.T) {
	mappings := &fakeMappings{list: []shippingDomain.MethodMapping{{ID: "m-1", ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"pn", "mp"}}}}
	uc := newMappingsUC(t, 2, mappings, &eventrecordtest.Outbox{})

	got, err := uc.Suggest(userCtx(), "flat_rate")
	require.NoError(t, err)
	assert.True(t, got.Mapped)
	assert.Equal(t, "mp", got.ProviderID, "PostNL is turned off")
	require.NotNil(t, got.CarrierID)
	assert.Equal(t, shippingDomain.CarrierPostNL, *got.CarrierID)

	got, err = uc.Suggest(userCtx(), "pickup")
	require.NoError(t, err)
	assert.False(t, got.Mapped)
}
