package tools_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/assistant/tools"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
)

type stubTenantSettings struct {
	out *settingsDomain.TenantSettings
	err error
}

func (s stubTenantSettings) Execute(context.Context) (*settingsDomain.TenantSettings, error) {
	return s.out, s.err
}

type stubCompany struct {
	out *settingsDomain.CompanyProfile
	err error
}

func (s stubCompany) Execute(context.Context) (*settingsDomain.CompanyProfile, error) {
	return s.out, s.err
}

type stubVATCodes struct {
	out []vat.Code
	err error
}

func (s stubVATCodes) Execute(context.Context) ([]vat.Code, error) { return s.out, s.err }

func TestGetTenantSettingsTool(t *testing.T) {
	tool := tools.NewGetTenantSettingsTool(stubTenantSettings{out: &settingsDomain.TenantSettings{
		DefaultCurrency: "EUR", Timezone: "Europe/Amsterdam", PricesIncludeTax: true, DefaultTaxCountry: "NL",
		LowStockThreshold: 5, ExpiryAlert: settingsDomain.ExpiryAlert{Enabled: true, Windows: []int{30, 7}},
	}})
	assertStrictDefinition(t, tool, "get_tenant_settings")

	got := call(t, tool, `{}`)

	assert.Equal(t, "EUR", got["default_currency"])
	assert.Equal(t, true, got["prices_include_tax"])
	assert.Equal(t, "NL", got["default_tax_country"])
	assert.EqualValues(t, 5, got["low_stock_threshold"])
	assert.Equal(t, []any{float64(30), float64(7)}, got["expiry_alert_windows_days"])
	assert.ErrorContains(t, callErr(t, tools.NewGetTenantSettingsTool(stubTenantSettings{err: errors.New("db down")}), `{}`), "db down")
}

func TestGetCompanyProfileTool(t *testing.T) {
	tool := tools.NewGetCompanyProfileTool(stubCompany{out: &settingsDomain.CompanyProfile{
		LegalName: "Sabor BV", VATNumber: "NL001", Email: "info@sabor.test",
		Address: settingsDomain.CompanyAddress{Street: "Main", HouseNumber: "1", PostalCode: "1000AA", City: "Utrecht", Country: "NL"},
	}})
	assertStrictDefinition(t, tool, "get_company_profile")

	got := call(t, tool, `{}`)

	assert.Equal(t, "Sabor BV", got["legal_name"])
	assert.Equal(t, "Main 1, 1000AA Utrecht, NL", got["address"])
	assert.ErrorContains(t, callErr(t, tools.NewGetCompanyProfileTool(stubCompany{err: errors.New("db down")}), `{}`), "db down")
}

func TestGetCompanyProfileTool_notSetUpYet(t *testing.T) {
	got := call(t, tools.NewGetCompanyProfileTool(stubCompany{}), `{}`)
	assert.Equal(t, false, got["configured"])
}

func TestListTaxSettingsTool(t *testing.T) {
	tool := tools.NewListTaxRatesTool(stubVATCodes{out: []vat.Code{
		{ID: "high", Name: "21% VAT", Kind: vat.Sales, RateBasisPoints: 2100, Active: true, IsDefault: true},
		{ID: "low", Name: "9% VAT", Kind: vat.Sales, RateBasisPoints: 900, Active: true},
		{ID: "in", Name: "Input VAT", Kind: vat.Purchase, RateBasisPoints: 2100, Active: true},
		{ID: "old", Name: "Old", Kind: vat.Sales, RateBasisPoints: 600},
	}})
	assertStrictDefinition(t, tool, "list_tax_rates")

	got := call(t, tool, `{}`)

	codes := got["vat_codes"].([]any)
	require.Len(t, codes, 2, "active sales codes only")
	assert.Equal(t, map[string]any{"id": "high", "name": "21% VAT", "rate_percent": 21.0, "is_default": true}, codes[0])
}

func TestListTaxSettingsTool_errors(t *testing.T) {
	assert.ErrorContains(t, callErr(t, tools.NewListTaxRatesTool(stubVATCodes{err: errors.New("db down")}), `{}`), "db down")
}
