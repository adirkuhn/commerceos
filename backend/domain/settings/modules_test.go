package settings_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/settings"
)

func TestParseModule(t *testing.T) {
	m, err := settings.ParseModule("buying")
	require.NoError(t, err)
	assert.Equal(t, settings.ModuleBuying, m)

	_, err = settings.ParseModule("nope")
	assert.ErrorIs(t, err, settings.ErrUnknownModule)
}

func TestModuleCatalog_EveryModuleIsOptional(t *testing.T) {
	for _, d := range settings.Modules() {
		set := settings.NewModuleSet(nil)
		require.NoError(t, turnOffDependants(set, d.ID), d.ID)
		assert.NoError(t, set.Change(d.ID, false), d.ID)
		assert.False(t, set.Enabled(d.ID), d.ID)
	}
}

// turnOffDependants turns off everything that builds on id, deepest first.
func turnOffDependants(set settings.ModuleSet, id settings.Module) error {
	for _, other := range settings.NeededBy(id) {
		if err := turnOffDependants(set, other); err != nil {
			return err
		}
		if err := set.Change(other, false); err != nil {
			return err
		}
	}
	return nil
}

func TestModuleCatalog_Requirements(t *testing.T) {
	cases := map[settings.Module][]settings.Module{
		settings.ModuleContacts:   nil,
		settings.ModuleCatalog:    nil,
		settings.ModuleSales:      {settings.ModuleContacts, settings.ModuleCatalog},
		settings.ModuleInvoices:   {settings.ModuleContacts},
		settings.ModuleChannels:   {settings.ModuleSales},
		settings.ModuleWarehouse:  {settings.ModuleSales},
		settings.ModuleBuying:     {settings.ModuleWarehouse, settings.ModuleContacts},
		settings.ModuleShipping:   {settings.ModuleWarehouse},
		settings.ModuleDeliveries: {settings.ModuleShipping},
		settings.ModuleFinancial:  {settings.ModuleInvoices},
		settings.ModuleMarketing:  {settings.ModuleSales},
		settings.ModuleReports:    {settings.ModuleSales},
		settings.ModuleAssistant:  nil,
	}
	for id, want := range cases {
		assert.Equal(t, want, settings.ModuleInfo(id).Requires, id)
	}
}

func TestNeededBy(t *testing.T) {
	assert.Equal(t, []settings.Module{settings.ModuleChannels, settings.ModuleWarehouse, settings.ModuleMarketing, settings.ModuleReports}, settings.NeededBy(settings.ModuleSales))
	assert.Equal(t, []settings.Module{settings.ModuleSales, settings.ModuleInvoices, settings.ModuleBuying}, settings.NeededBy(settings.ModuleContacts))
	assert.Empty(t, settings.NeededBy(settings.ModuleAssistant))
}

func TestModuleSet_TurningOffWhatOthersNeedIsRefused(t *testing.T) {
	set := settings.NewModuleSet(nil)

	assert.ErrorIs(t, set.Change(settings.ModuleContacts, false), settings.ErrModuleInUse)
	assert.ErrorIs(t, set.Change(settings.ModuleSales, false), settings.ErrModuleInUse)
}

func TestNewModuleSet_DefaultsWhenNothingSaved(t *testing.T) {
	set := settings.NewModuleSet(nil)

	assert.True(t, set.Enabled(settings.ModuleWarehouse))
	assert.True(t, set.Enabled(settings.ModuleMarketing))
	// AI stays off until a shop turns it on.
	assert.False(t, set.Enabled(settings.ModuleAssistant))
}

func TestNewModuleSet_SavedChoicesWin(t *testing.T) {
	set := settings.NewModuleSet(map[settings.Module]bool{settings.ModuleMarketing: false, settings.ModuleAssistant: true})

	assert.False(t, set.Enabled(settings.ModuleMarketing))
	assert.True(t, set.Enabled(settings.ModuleAssistant))
}

func TestNewModuleSet_NeedsItsRequirements(t *testing.T) {
	// A saved "on" is not enough when what it builds on is off.
	set := settings.NewModuleSet(map[settings.Module]bool{settings.ModuleWarehouse: false, settings.ModuleBuying: true})

	assert.False(t, set.Enabled(settings.ModuleBuying))
}

func TestModuleSet_Change(t *testing.T) {
	cases := []struct {
		name    string
		saved   map[settings.Module]bool
		module  settings.Module
		enabled bool
		wantErr error
	}{
		{"turn off optional", nil, settings.ModuleMarketing, false, nil},
		{"turn on optional", nil, settings.ModuleAssistant, true, nil},
		{"turning on what is on", nil, settings.ModuleCatalog, true, nil},
		{"assistant has no needs", nil, settings.ModuleAssistant, false, nil},
		{"requirement off", map[settings.Module]bool{settings.ModuleWarehouse: false}, settings.ModuleBuying, true, settings.ErrModuleRequirementOff},
		{"still needed by another", nil, settings.ModuleWarehouse, false, settings.ErrModuleInUse},
		{"not needed once dependant is off", map[settings.Module]bool{settings.ModuleBuying: false}, settings.ModuleWarehouse, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			set := settings.NewModuleSet(tc.saved)
			err := set.Change(tc.module, tc.enabled)
			if tc.wantErr != nil {
				assert.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestNewModuleSet_FinancialModulesStartOff(t *testing.T) {
	// Shops that never chose keep the CommerceOS they know.
	set := settings.NewModuleSet(nil)

	assert.False(t, set.Enabled(settings.ModuleInvoices))
	assert.False(t, set.Enabled(settings.ModuleFinancial))
}

func TestModuleSet_FinancialBuildsOnInvoices(t *testing.T) {
	assert.Equal(t, []settings.Module{settings.ModuleInvoices}, settings.ModuleInfo(settings.ModuleFinancial).Requires)

	set := settings.NewModuleSet(nil)
	assert.ErrorIs(t, set.Change(settings.ModuleFinancial, true), settings.ErrModuleRequirementOff)

	require.NoError(t, set.Change(settings.ModuleInvoices, true))
	require.NoError(t, set.Change(settings.ModuleFinancial, true))
	assert.True(t, set.Enabled(settings.ModuleFinancial))
	assert.ErrorIs(t, set.Change(settings.ModuleInvoices, false), settings.ErrModuleInUse)
}

func TestModuleSet_List_InCatalogOrder(t *testing.T) {
	list := settings.NewModuleSet(nil).List()

	require.Len(t, list, len(settings.Modules()))
	assert.Equal(t, settings.ModuleContacts, list[0].ID)
	for _, s := range list {
		if s.ID == settings.ModuleBuying {
			assert.Equal(t, []settings.Module{settings.ModuleWarehouse, settings.ModuleContacts}, s.Requires)
		}
	}
}

func TestNewModuleSet_ShippingStartsOff(t *testing.T) {
	set := settings.NewModuleSet(nil)

	assert.False(t, set.Enabled(settings.ModuleShipping))
	require.NoError(t, set.Change(settings.ModuleShipping, true))
	assert.True(t, set.Enabled(settings.ModuleShipping))
}

func TestNewModuleSet_DeliveriesStartsOff(t *testing.T) {
	set := settings.NewModuleSet(nil)
	require.NoError(t, set.Change(settings.ModuleShipping, true))

	assert.False(t, set.Enabled(settings.ModuleDeliveries))
	require.NoError(t, set.Change(settings.ModuleDeliveries, true))
	assert.True(t, set.Enabled(settings.ModuleDeliveries))
}

func TestModuleSet_DeliveriesNeedsShipping(t *testing.T) {
	set := settings.NewModuleSet(nil)

	assert.ErrorIs(t, set.Change(settings.ModuleDeliveries, true), settings.ErrModuleRequirementOff)
	require.NoError(t, set.Change(settings.ModuleShipping, true))
	require.NoError(t, set.Change(settings.ModuleDeliveries, true))
	assert.ErrorIs(t, set.Change(settings.ModuleShipping, false), settings.ErrModuleInUse)
}

func TestModuleSet_ShippingBuildsOnWarehouse(t *testing.T) {
	set := settings.NewModuleSet(nil)
	require.NoError(t, set.Change(settings.ModuleShipping, true))

	assert.ErrorIs(t, set.Change(settings.ModuleWarehouse, false), settings.ErrModuleInUse)
}
