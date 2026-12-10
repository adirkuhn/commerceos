package ledger_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/chartscheme"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func withIDs(accounts []ledger.Account) []ledger.Account {
	for i := range accounts {
		accounts[i].ID = "acc-" + accounts[i].Code
	}
	return accounts
}

func dutchCodes() []vat.Code {
	codes := vat.SeedFor("NL", "nl")
	codes = append(codes, vat.OSSSeed("NL", len(codes))[0])
	for i := range codes {
		codes[i].ID = "code-" + strconv.Itoa(i)
	}
	return codes
}

func TestPlanRevenueAccounts_RGSChartTakesTheTurnoverOfEachBox(t *testing.T) {
	chart, err := ledger.Plan(chartscheme.DutchRGS, ledger.SuggestedSections(chartscheme.DutchRGS), "nl")
	require.NoError(t, err)
	chart = withIDs(chart)
	codes := dutchCodes()

	got := ledger.PlanRevenueAccounts(chart, codes)

	byKey := map[string]string{}
	for _, c := range codes {
		if id, ok := got[c.ID]; ok {
			key := c.Key
			if c.Country != "" {
				key = "oss"
			}
			byKey[key] = id
		}
	}
	assert.Equal(t, map[string]string{
		"sales_high":        "acc-8002010",
		"sales_low":         "acc-8002020",
		"sales_zero":        "acc-8002060",
		"sales_reverse":     "acc-8002060",
		"sales_eu":          "acc-8002090",
		"sales_eu_services": "acc-8002090",
		"sales_export":      "acc-8002080",
		"oss":               "acc-8002100",
	}, byKey, "exempt sales report to no box and purchase codes have no turnover")
}

func TestPlanRevenueAccounts_KeepsAPickAndSkipsBoxesWithoutAnAccount(t *testing.T) {
	picked := "acc-own"
	codes := []vat.Code{
		{ID: "high", Kind: vat.Sales, Boxes: []string{"1a"}, RevenueAccountID: &picked},
		{ID: "low", Kind: vat.Sales, Boxes: []string{"1b"}},
	}
	archived := time.Now()
	codes = append(codes, vat.Code{ID: "zero", Kind: vat.Sales, Boxes: []string{"1e"}})
	chart := []ledger.Account{
		{ID: "acc-1a", Taxonomy: "WOmzNohOlh", Type: ledger.Revenue},
		{ID: "acc-1b", Taxonomy: "WOmzNohOlv", Type: ledger.Expenses},
		{ID: "acc-1e", Taxonomy: "WOmzNohOlg", Type: ledger.Revenue, ArchivedAt: &archived},
	}
	assert.Empty(t, ledger.PlanRevenueAccounts(chart, codes),
		"a code with its account keeps it; only a revenue account takes turnover, and not an archived one")
	assert.Empty(t, ledger.PlanRevenueAccounts(nil, dutchCodes()), "an empty chart has none to give")
}
