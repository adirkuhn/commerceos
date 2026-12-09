package ledger_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

func TestPlanStockAccounts_empty_chart_gets_new_accounts(t *testing.T) {
	chart := []ledger.Account{{ID: "a1", Code: "3000", Name: "Something", Type: ledger.CurrentAssets}}
	s, err := ledger.PlanStockAccounts(chart, nil, "", "en")
	require.NoError(t, err)
	require.Len(t, s.Create, 5)
	assert.Nil(t, s.Assign)
	assert.Equal(t, ledger.RoleStock, s.Create[0].Role)
	assert.Equal(t, "3001", s.Create[0].Code, "3000 is taken, the next free number is used")
	assert.Equal(t, "Stock", s.Create[0].Name)
	assert.Equal(t, ledger.CurrentAssets, s.Create[0].Type)
	assert.Equal(t, ledger.RoleGoodsReceived, s.Create[1].Role)
	assert.Equal(t, ledger.CurrentLiabilities, s.Create[1].Type)
	assert.Equal(t, ledger.CostOfSales, s.Create[2].Type)
}

func TestPlanStockAccounts_rgs_chart_reuses_accounts_with_the_role_code(t *testing.T) {
	chart := []ledger.Account{
		{ID: "stock", Code: "3001010", Taxonomy: "BVrdHanVoo", Type: ledger.CurrentAssets},
		{ID: "cogs", Code: "7005010", Taxonomy: "WKprInhInh", Type: ledger.CostOfSales},
	}
	s, err := ledger.PlanStockAccounts(chart, nil, chartscheme.DutchRGS, "nl")
	require.NoError(t, err)
	assert.Equal(t, map[ledger.Role]string{ledger.RoleStock: "stock", ledger.RoleCostOfSales: "cogs"}, s.Assign)
	require.Len(t, s.Create, 3)
	assert.Equal(t, "BSchOpaNto", s.Create[0].Taxonomy)
	assert.Equal(t, "1210010", s.Create[0].Code)
	assert.Equal(t, "Nog te ontvangen facturen", s.Create[0].Name)
}

func TestPlanStockAccounts_picks_and_held_roles(t *testing.T) {
	chart := []ledger.Account{
		{ID: "s", Code: "3000", Role: ledger.RoleStock},
		{ID: "x", Code: "7100"},
		{ID: "d", Code: "1300", Role: ledger.RoleDebtors},
	}
	s, err := ledger.PlanStockAccounts(chart, map[ledger.Role]string{ledger.RoleCostOfSales: "x"}, "", "en")
	require.NoError(t, err)
	assert.Equal(t, map[ledger.Role]string{ledger.RoleCostOfSales: "x"}, s.Assign)
	assert.Len(t, s.Create, 3, "stock is held already, cost of sales is picked")

	_, err = ledger.PlanStockAccounts(chart, map[ledger.Role]string{ledger.RoleStock: "nope"}, "", "en")
	assert.ErrorIs(t, err, ledger.ErrStockAccountUnknown)
	_, err = ledger.PlanStockAccounts(chart, map[ledger.Role]string{ledger.RoleStock: "d"}, "", "en")
	assert.ErrorIs(t, err, ledger.ErrStockAccountTaken)
	_, err = ledger.PlanStockAccounts(chart, map[ledger.Role]string{ledger.RoleCostOfSales: "x", ledger.RoleStockDifferences: "x"}, "", "en")
	assert.ErrorIs(t, err, ledger.ErrStockAccountTaken)
}

func TestPlanStockAccounts_complete_chart_needs_nothing(t *testing.T) {
	var chart []ledger.Account
	for i, r := range ledger.StockRoles() {
		chart = append(chart, ledger.Account{ID: string(rune('a' + i)), Code: string(rune('a' + i)), Role: r})
	}
	s, err := ledger.PlanStockAccounts(chart, nil, "", "en")
	require.NoError(t, err)
	assert.True(t, s.None())
}
