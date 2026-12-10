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
	assert.Len(t, accounts, len(ledger.AllRoles())+7, "the uses, and the retail accounts no use takes")
}

func TestPlan_DutchRGSWithTheSuggestedSectionsLeavesNoUseEmpty(t *testing.T) {
	accounts, err := ledger.Plan(chartscheme.DutchRGS, ledger.SuggestedSections(chartscheme.DutchRGS), "nl")

	require.NoError(t, err)
	accounts = withIDs(accounts)
	roles := byRole(accounts)
	for _, r := range ledger.AllRoles() {
		a, ok := roles[r.Role]
		require.True(t, ok, r.Role)
		assert.Equal(t, r.Role.ProfitAndLoss(), a.Type.ProfitAndLoss(), "%s on %s %s", r.Role, a.Code, a.Name)
		assert.NoError(t, ledger.CheckRolePick(accounts, r.Role, a.ID, false), r.Role)
	}
	assert.Equal(t, "3001010", roles[ledger.RoleStock].Code)
	assert.Equal(t, "1210010", roles[ledger.RoleGoodsReceived].Code)
	assert.Equal(t, "0215010", roles[ledger.RoleFixedAssets].Code)
	assert.Equal(t, "0215020", roles[ledger.RoleAccumulatedDepreciation].Code)
	assert.Equal(t, "4102090", roles[ledger.RoleDepreciation].Code)
	assert.Equal(t, "4106090", roles[ledger.RoleDisposalResult].Code)
	codes := map[string]bool{}
	for _, a := range accounts {
		codes[a.Code] = true
	}
	assert.Len(t, codes, len(accounts), "numbers are unique in a chart")
	for _, code := range []string{"1003020", "1003010", "4210030", "4001010", "8002020"} {
		assert.True(t, codes[code], "a retail shop's %s is there", code)
	}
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

// The retail accounts of issue #3: RGS's own code where it has one, the
// scheme's additions where it has none, in every chart set up from RGS.
func TestPlan_DutchRGSHasTheRetailAccounts(t *testing.T) {
	for _, sections := range [][]string{ledger.SuggestedSections(chartscheme.DutchRGS), nil} {
		accounts, err := ledger.Plan(chartscheme.DutchRGS, sections, "nl")
		require.NoError(t, err)

		byCode := map[string]ledger.Account{}
		for _, a := range accounts {
			_, dup := byCode[a.Code]
			require.False(t, dup, "number %s twice", a.Code)
			byCode[a.Code] = a
		}
		for _, want := range []struct {
			code, name, taxonomy string
			typ                  ledger.Type
		}{
			{"7005025", "Derving en bederf handelsgoederen", "WKprInh", ledger.CostOfSales},
			{"1209170", "Vouchers uitstaand", "BSchOvsVou", ledger.CurrentLiabilities},
			{"1105110", "Tussenrekening Mollie", "BVorTus", ledger.CurrentAssets},
			{"1105120", "Tussenrekening Stripe", "BVorTus", ledger.CurrentAssets},
			{"1105130", "Tussenrekening PayPal", "BVorTus", ledger.CurrentAssets},
			{"1105140", "Tussenrekening bol.com", "BVorTus", ledger.CurrentAssets},
			{"4202270", "Verpakkingsmaterialen", "WBedEemVpm", ledger.Expenses},
			{"4210045", "Transactiekosten betaalproviders", "WBedAdl", ledger.Expenses},
		} {
			a, ok := byCode[want.code]
			require.True(t, ok, "%s %s", want.code, want.name)
			assert.Equal(t, want.name, a.Name)
			assert.Equal(t, want.taxonomy, a.Taxonomy, want.code)
			assert.Equal(t, want.typ, a.Type, want.code)
		}
		fees := byRole(accounts)[ledger.RolePaymentFees]
		assert.Equal(t, "4210045", fees.Code, "payment fees no longer share bank costs")
		if len(sections) > 0 {
			assert.Empty(t, byCode["4210040"].Role, "bank costs keep no use")
		}
	}
}

// A chart set up before keeps its uses: payment fees on bank costs is
// still a valid pick, and adding stock books does not touch it.
func TestPlan_anOlderChartKeepsItsPaymentFeesAccount(t *testing.T) {
	accounts := withIDs([]ledger.Account{
		{Code: "4210040", Name: "Bankkosten", Type: ledger.Expenses, Taxonomy: "WBedAdlBan", Role: ledger.RolePaymentFees},
	})
	require.NoError(t, ledger.CheckRolePick(accounts, ledger.RolePaymentFees, accounts[0].ID, false))
	setup, err := ledger.PlanStockAccounts(accounts, nil, chartscheme.DutchRGS, "nl")
	require.NoError(t, err)
	for role := range setup.Assign {
		assert.NotEqual(t, ledger.RolePaymentFees, role)
	}
	for _, a := range setup.Create {
		assert.NotEqual(t, ledger.RolePaymentFees, a.Role)
	}
}
