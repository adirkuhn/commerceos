package setup_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/setup"
)

func fullProfile() *settings.CompanyProfile {
	return &settings.CompanyProfile{
		LegalName: "Example Shop B.V.", VATNumber: "NL123456782B01", ChamberOfCommerce: "12345678",
		Address: settings.CompanyAddress{Street: "Voorbeeldstraat", HouseNumber: "1", PostalCode: "1234 AB", City: "Amsterdam", Country: "NL"},
	}
}

func modules(on ...settings.Module) settings.ModuleSet {
	saved := map[settings.Module]bool{settings.ModuleInvoices: false, settings.ModuleFinancial: false}
	for _, m := range on {
		saved[m] = true
	}
	return settings.NewModuleSet(saved)
}

func steps(c setup.Checklist) []setup.Step {
	var out []setup.Step
	for _, it := range c.Items {
		out = append(out, it.Step)
	}
	return out
}

func item(t *testing.T, c setup.Checklist, s setup.Step) setup.Item {
	t.Helper()
	for _, it := range c.Items {
		if it.Step == s {
			return it
		}
	}
	require.Failf(t, "step missing", "%s not in the checklist", s)
	return setup.Item{}
}

func TestBuild_StepsFollowTheModules(t *testing.T) {
	base := setup.Build(setup.Facts{Modules: modules()})
	assert.Equal(t, []setup.Step{setup.StepCompany, setup.StepTimezone, setup.StepModules, setup.StepEmail, setup.StepLayout}, steps(base),
		"sales is on by default, so the layout counts; invoices and financial are off")

	all := setup.Build(setup.Facts{Modules: modules(settings.ModuleInvoices, settings.ModuleFinancial)})
	assert.Equal(t, []setup.Step{setup.StepCompany, setup.StepTimezone, setup.StepModules, setup.StepEmail, setup.StepLayout,
		setup.StepChart, setup.StepPeriods, setup.StepBank, setup.StepWorkflow, setup.StepPaymentMethods}, steps(all))

	noSales := settings.NewModuleSet(map[settings.Module]bool{settings.ModuleSales: false})
	assert.NotContains(t, steps(setup.Build(setup.Facts{Modules: noSales})), setup.StepLayout, "no sales and no invoices: no documents to lay out")
}

func TestBuild_EmptyShopHasEverythingToDo(t *testing.T) {
	c := setup.Build(setup.Facts{Modules: modules()})
	assert.Equal(t, 0, c.Done)
	assert.Equal(t, 5, c.Total)
	assert.False(t, c.Complete)
	for _, it := range c.Items {
		assert.Equal(t, setup.Todo, it.Status, it.Step)
	}
	assert.Equal(t, []string{"legal_name", "address", "vat_number", "kvk_number"}, item(t, c, setup.StepCompany).Missing)
}

func TestBuild_CompanyProfile(t *testing.T) {
	c := setup.Build(setup.Facts{Modules: modules(), Profile: fullProfile()})
	assert.Equal(t, setup.Done, item(t, c, setup.StepCompany).Status)

	p := fullProfile()
	p.Address.City = ""
	assert.Equal(t, []string{"address"}, item(t, setup.Build(setup.Facts{Modules: modules(), Profile: p}), setup.StepCompany).Missing)

	kor := fullProfile()
	kor.VATNumber, kor.SmallBusinessScheme = "", true
	assert.Equal(t, setup.Done, item(t, setup.Build(setup.Facts{Modules: modules(), Profile: kor}), setup.StepCompany).Status,
		"a shop in the small business scheme charges no VAT")

	abroad := fullProfile()
	abroad.ChamberOfCommerce, abroad.Address.Country = "", "DE"
	assert.Equal(t, setup.Done, item(t, setup.Build(setup.Facts{Modules: modules(), Profile: abroad}), setup.StepCompany).Status,
		"the KVK number is Dutch")

	noKVK := fullProfile()
	noKVK.ChamberOfCommerce = ""
	assert.Equal(t, []string{"kvk_number"}, item(t, setup.Build(setup.Facts{Modules: modules(), Profile: noKVK}), setup.StepCompany).Missing)
}

func TestBuild_SimpleSteps(t *testing.T) {
	f := setup.Facts{
		Modules: modules(settings.ModuleInvoices, settings.ModuleFinancial), Profile: fullProfile(),
		Timezone: "Europe/Amsterdam", ModulesChosen: true, Email: setup.EmailConnected,
		Layouts: 1, LayoutLogo: true, Chart: true, BookkeepingConfirmed: true,
		BankAccounts: 1, BankFed: true, WorkflowReviewed: true,
	}
	c := setup.Build(f)
	assert.Equal(t, 10, c.Done)
	assert.Equal(t, 10, c.Total)
	assert.True(t, c.Complete)
	for _, it := range c.Items {
		assert.Equal(t, setup.Done, it.Status, it.Step)
		assert.Empty(t, it.Missing, it.Step)
	}
}

func TestBuild_Email(t *testing.T) {
	assert.Equal(t, setup.Todo, item(t, setup.Build(setup.Facts{Modules: modules()}), setup.StepEmail).Status)
	failing := item(t, setup.Build(setup.Facts{Modules: modules(), Email: setup.EmailFailing}), setup.StepEmail)
	assert.Equal(t, setup.Attention, failing.Status, "a connection that fails to send needs fixing")
}

func TestBuild_LayoutWithoutLogoIsDoneButSaysSo(t *testing.T) {
	it := item(t, setup.Build(setup.Facts{Modules: modules(), Layouts: 1}), setup.StepLayout)
	assert.Equal(t, setup.Done, it.Status)
	assert.Equal(t, []string{"logo"}, it.Missing)
}

func TestBuild_BankNeedsStatementsOrAConnection(t *testing.T) {
	fin := modules(settings.ModuleInvoices, settings.ModuleFinancial)
	assert.Equal(t, []string{"account"}, item(t, setup.Build(setup.Facts{Modules: fin}), setup.StepBank).Missing)
	it := item(t, setup.Build(setup.Facts{Modules: fin, BankAccounts: 2}), setup.StepBank)
	assert.Equal(t, setup.Todo, it.Status)
	assert.Equal(t, []string{"transactions"}, it.Missing)
}

// A payment method used lately that has no place for its money (#92) needs
// the shop's attention: settling and rules by account skip it.
func TestBuild_PaymentMethodsUsedLatelyNeedAPlace(t *testing.T) {
	inv := modules(settings.ModuleInvoices)
	it := item(t, setup.Build(setup.Facts{Modules: inv}), setup.StepPaymentMethods)
	assert.Equal(t, setup.Done, it.Status, "no orders: nothing to map")

	it = item(t, setup.Build(setup.Facts{Modules: inv, UnmappedMethods: 2}), setup.StepPaymentMethods)
	assert.Equal(t, setup.Attention, it.Status)
	assert.Equal(t, []string{"unmapped"}, it.Missing)
}

func TestBuild_Dismissed(t *testing.T) {
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	c := setup.Build(setup.Facts{Modules: modules(), DismissedAt: &at})
	require.NotNil(t, c.DismissedAt)
	assert.Equal(t, at, *c.DismissedAt)
	assert.False(t, c.Complete)
}
