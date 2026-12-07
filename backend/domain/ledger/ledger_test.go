package ledger_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

func byRole(accounts []ledger.Account) map[ledger.Role]ledger.Account {
	out := map[ledger.Role]ledger.Account{}
	for _, a := range accounts {
		if a.Role != "" {
			out[a.Role] = a
		}
	}
	return out
}

func TestPlan_EmptyChartHasOnlyTheRequiredAccounts(t *testing.T) {
	accounts, err := ledger.Plan("", nil, "en")

	require.NoError(t, err)
	roles := byRole(accounts)
	assert.Len(t, accounts, len(ledger.Roles()))
	for _, r := range ledger.Roles() {
		a, ok := roles[r]
		require.True(t, ok, r)
		assert.NotEmpty(t, a.Code, r)
		assert.NotEmpty(t, a.Name, r)
		assert.Empty(t, a.Taxonomy, "no scheme, no codes from it")
		assert.True(t, a.Type.Valid(), r)
	}
	assert.Equal(t, "Debtors", roles[ledger.RoleDebtors].Name)
	assert.Equal(t, ledger.CurrentAssets, roles[ledger.RoleDebtors].Type)
	assert.Equal(t, ledger.Revenue, roles[ledger.RoleSales].Type)
}

func TestPlan_RequiredNamesFollowTheLanguage(t *testing.T) {
	accounts, err := ledger.Plan("", nil, "nl")
	require.NoError(t, err)
	assert.Equal(t, "Debiteuren", byRole(accounts)[ledger.RoleDebtors].Name)
}

func TestPlan_DutchRGSTakesTheRequiredAccountsFromTheScheme(t *testing.T) {
	accounts, err := ledger.Plan(chartscheme.DutchRGS, nil, "en")

	require.NoError(t, err)
	roles := byRole(accounts)
	assert.Equal(t, "BVorDebHad", roles[ledger.RoleDebtors].Taxonomy)
	assert.Equal(t, "1101010", roles[ledger.RoleDebtors].Code)
	assert.Equal(t, "Handelsdebiteuren nominaal", roles[ledger.RoleDebtors].Name)
	assert.Equal(t, "BSchBepBoo", roles[ledger.RoleInputVAT].Taxonomy)
	assert.Equal(t, ledger.LiquidAssets, roles[ledger.RoleBank].Type)
	assert.Len(t, accounts, len(ledger.Roles()))
}

func TestPlan_AddsTheBasicAccountsOfEachChosenSectionOnce(t *testing.T) {
	scheme, _ := chartscheme.Lookup(chartscheme.DutchRGS)

	accounts, err := ledger.Plan(chartscheme.DutchRGS, []string{"WBedKan", "BLimBan", "WBedKan"}, "en")

	require.NoError(t, err)
	seen := map[string]int{}
	for _, a := range accounts {
		seen[a.Taxonomy]++
	}
	for _, it := range scheme.Accounts("WBedKan") {
		assert.Equal(t, 1, seen[it.Code], it.Code)
	}
	for _, it := range scheme.Accounts("BLimBan") {
		assert.Equal(t, 1, seen[it.Code], "the bank account is required and in the section: once")
	}
	for _, a := range accounts {
		if a.Taxonomy == "WBedKanKan" {
			assert.Equal(t, ledger.Expenses, a.Type)
		}
	}
}

func TestPlan_Rejects(t *testing.T) {
	_, err := ledger.Plan("nope", nil, "en")
	assert.ErrorIs(t, err, ledger.ErrUnknownScheme)

	_, err = ledger.Plan(chartscheme.DutchRGS, []string{"WNope"}, "en")
	assert.ErrorIs(t, err, ledger.ErrUnknownSection)

	_, err = ledger.Plan("", []string{"WBedKan"}, "en")
	assert.ErrorIs(t, err, ledger.ErrUnknownSection, "an empty chart has no sections")
}

func TestSuggestedSections_AreRealSections(t *testing.T) {
	scheme, _ := chartscheme.Lookup(chartscheme.DutchRGS)
	suggested := ledger.SuggestedSections(chartscheme.DutchRGS)

	require.NotEmpty(t, suggested)
	for _, code := range suggested {
		it, ok := scheme.Item(code)
		require.True(t, ok, code)
		assert.Equal(t, 3, it.Level, code)
	}
	assert.Empty(t, ledger.SuggestedSections(""))
}

func TestTypeOf_EveryRGSHeadingHasAType(t *testing.T) {
	scheme, _ := chartscheme.Lookup(chartscheme.DutchRGS)
	for _, h := range scheme.Headings() {
		assert.True(t, ledger.TypeOfHeading(h.Code).Valid(), h.Code)
	}
}

func TestType_ProfitAndLoss(t *testing.T) {
	for _, ty := range []ledger.Type{ledger.Revenue, ledger.CostOfSales, ledger.Expenses, ledger.FinancialIncome, ledger.Taxes} {
		assert.True(t, ty.ProfitAndLoss(), ty)
	}
	for _, ty := range []ledger.Type{ledger.FixedAssets, ledger.LiquidAssets, ledger.Equity, ledger.CurrentLiabilities} {
		assert.False(t, ty.ProfitAndLoss(), ty)
	}
}

func TestImportPlan_HasEveryRoleWithItsRGSCode(t *testing.T) {
	accounts := ledger.ImportPlan("nl")
	roles := byRole(accounts)
	for _, r := range ledger.Roles() {
		a, ok := roles[r]
		require.True(t, ok, r)
		assert.NotEmpty(t, a.Taxonomy, r)
	}
	assert.Equal(t, "BVorDebHad", roles[ledger.RoleDebtors].Taxonomy)
	assert.Equal(t, "Debiteuren", roles[ledger.RoleDebtors].Name)
}
