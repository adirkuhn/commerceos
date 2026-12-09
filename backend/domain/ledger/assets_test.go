package ledger_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

func TestPlanAssetAccounts_EmptyChartGetsNewAccounts(t *testing.T) {
	s, err := ledger.PlanAssetAccounts(nil, nil, "", "en")
	require.NoError(t, err)
	require.Len(t, s.Create, 4)
	assert.Equal(t, ledger.AssetRoles(), []ledger.Role{s.Create[0].Role, s.Create[1].Role, s.Create[2].Role, s.Create[3].Role})
	assert.Equal(t, ledger.FixedAssets, s.Create[0].Type)
	assert.Equal(t, ledger.FixedAssets, s.Create[1].Type, "accumulated depreciation sits against the cost")
	assert.Equal(t, ledger.Expenses, s.Create[2].Type)
	assert.Equal(t, "Depreciation", s.Create[2].Name)
}

func TestPlanAssetAccounts_RGSChartReusesTheInventoryAccounts(t *testing.T) {
	chart := []ledger.Account{
		{ID: "cost", Code: "0215010", Taxonomy: "BMvaBeiVvp", Type: ledger.FixedAssets},
		{ID: "dep", Code: "0215020", Taxonomy: "BMvaBeiCae", Type: ledger.FixedAssets},
	}
	s, err := ledger.PlanAssetAccounts(chart, nil, chartscheme.DutchRGS, "nl")
	require.NoError(t, err)
	assert.Equal(t, map[ledger.Role]string{ledger.RoleFixedAssets: "cost", ledger.RoleAccumulatedDepreciation: "dep"}, s.Assign)
	require.Len(t, s.Create, 2)
	assert.Equal(t, "WAfsAmvBei", s.Create[0].Taxonomy)
	assert.Equal(t, "WAfsRvmBei", s.Create[1].Taxonomy)
}

func TestPlanAssetAccounts_Refusals(t *testing.T) {
	chart := []ledger.Account{{ID: "d", Role: ledger.RoleDebtors}}
	_, err := ledger.PlanAssetAccounts(chart, map[ledger.Role]string{ledger.RoleDepreciation: "nope"}, "", "en")
	assert.ErrorIs(t, err, ledger.ErrAssetAccountUnknown)
	_, err = ledger.PlanAssetAccounts(chart, map[ledger.Role]string{ledger.RoleDepreciation: "d"}, "", "en")
	assert.ErrorIs(t, err, ledger.ErrAssetAccountTaken)
}
