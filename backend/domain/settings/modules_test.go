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

func TestModuleCatalog_CoreIsMandatory(t *testing.T) {
	for _, id := range []settings.Module{settings.ModuleContacts, settings.ModuleSales, settings.ModuleCatalog} {
		assert.True(t, settings.ModuleInfo(id).Mandatory, id)
	}
	assert.False(t, settings.ModuleInfo(settings.ModuleMarketing).Mandatory)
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

func TestNewModuleSet_MandatoryAlwaysOn(t *testing.T) {
	set := settings.NewModuleSet(map[settings.Module]bool{settings.ModuleSales: false})

	assert.True(t, set.Enabled(settings.ModuleSales))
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
		{"mandatory cannot be turned off", nil, settings.ModuleCatalog, false, settings.ErrModuleMandatory},
		{"mandatory may be turned on", nil, settings.ModuleCatalog, true, nil},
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
			assert.Equal(t, []settings.Module{settings.ModuleWarehouse}, s.Requires)
		}
	}
}
