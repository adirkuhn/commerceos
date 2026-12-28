package incometax

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
)

func acct(id, code string, t ledger.Type, taxonomy string) ledger.Account {
	return ledger.Account{ID: id, Code: code, Name: "acc " + code, Type: t, Taxonomy: taxonomy}
}

func TestLineOfAnAccount(t *testing.T) {
	cases := []struct {
		a      ledger.Account
		key    Line
		byType bool
	}{
		{acct("1", "1000", ledger.LiquidAssets, "BLimKasKas"), Cash, false},
		{acct("2", "1300", ledger.CurrentAssets, "BVorDebHad"), TradeReceivables, false},
		{acct("3", "1310", ledger.CurrentAssets, "BVorOvrRcb"), OtherReceivables, false},
		{acct("4", "1600", ledger.CurrentLiabilities, "bschcrehac"), TradePayables, false},
		{acct("5", "1700", ledger.CurrentLiabilities, "BSchBepBtw"), OtherPayables, false},
		{acct("6", "0510", ledger.Equity, "BEivKapOnd"), Equity, false},
		{acct("7", "8000", ledger.Revenue, "WOmzNopOlh"), Turnover, false},
		{acct("8", "4300", ledger.Expenses, "WBedHuiHur"), Housing, false},
		{acct("9", "4400", ledger.Expenses, "WBedAutBra"), Vehicles, false},
		{acct("10", "4410", ledger.Expenses, "WBedTraVrk"), Vehicles, false},
		{acct("11", "4500", ledger.Expenses, "WBedVkkRea"), Selling, false},
		{acct("12", "4900", ledger.Expenses, "WBedKanKan"), OtherCosts, false},
		{acct("13", "7000", ledger.CostOfSales, "WKprInkHan"), CostOfGoods, false},
		{acct("14", "4800", ledger.Expenses, "WAfsMvaBed"), Depreciation, false},
		{acct("15", "4000", ledger.Expenses, "WPerLesSal"), Personnel, false},
		{acct("16", "9000", ledger.FinancialIncome, "WFbeRlaRbl"), Financial, false},
		{acct("17", "0100", ledger.FixedAssets, "BMvaMeiMei"), TangibleFixedAssets, false},
		// No RGS code: placed by the account's type.
		{acct("20", "8100", ledger.Revenue, ""), Turnover, true},
		{acct("21", "4999", ledger.Expenses, ""), OtherCosts, true},
		{acct("22", "1999", ledger.CurrentAssets, ""), OtherReceivables, true},
		{acct("23", "0999", ledger.FixedAssets, ""), TangibleFixedAssets, true},
		{acct("24", "2999", ledger.LongTermLiabilities, ""), LongTermDebt, true},
		{acct("25", "9999", ledger.Taxes, ""), OtherCosts, true},
		// An RGS code of the other statement than the account's type: by type.
		{acct("26", "8200", ledger.Revenue, "BLimKasKas"), Turnover, true},
		// An unknown RGS heading: by type.
		{acct("27", "1500", ledger.LiquidAssets, "BXyz"), Cash, true},
	}
	for _, c := range cases {
		key, byType := LineOf(c.a)
		assert.Equal(t, c.key, key, c.a.Code)
		assert.Equal(t, c.byType, byType, c.a.Code)
	}
}

func TestBalanceGroupsAccountsIntoTheFormLines(t *testing.T) {
	chart := []ledger.Account{
		acct("cash", "1000", ledger.LiquidAssets, "BLimBanRba"),
		acct("deb", "1300", ledger.CurrentAssets, "BVorDebHad"),
		acct("cred", "1600", ledger.CurrentLiabilities, "BSchCreHac"),
		acct("cap", "0510", ledger.Equity, "BEivKapOnd"),
		acct("sales", "8000", ledger.Revenue, "WOmzNopOlh"),
		acct("idle", "1100", ledger.LiquidAssets, "BLimKasKas"),
	}
	// Debit positive. At the start: 500 cash = 500 capital. At the end the
	// year's sale of 1000 is not closed yet: it shows in the equity line.
	start := map[string]int64{"cash": 500, "cap": -500}
	end := map[string]int64{"cash": 1300, "deb": 400, "cred": -200, "cap": -500, "sales": -1000}

	b := NewBalance(chart, start, end)
	require.Len(t, b.Assets, 2)
	assert.Equal(t, TradeReceivables, b.Assets[0].Key)
	assert.Equal(t, Cash, b.Assets[1].Key)
	assert.Equal(t, int64(500), b.Assets[1].StartMinor)
	assert.Equal(t, int64(1300), b.Assets[1].EndMinor)
	require.Len(t, b.Assets[1].Accounts, 1, "an account at 0 on both days is left out")

	require.Len(t, b.Liabilities, 2)
	assert.Equal(t, Equity, b.Liabilities[0].Key)
	assert.Equal(t, int64(500), b.Liabilities[0].StartMinor)
	assert.Equal(t, int64(1500), b.Liabilities[0].EndMinor)
	assert.Equal(t, int64(1000), b.UnclosedResultEndMinor)
	assert.Equal(t, TradePayables, b.Liabilities[1].Key)
	assert.Equal(t, int64(200), b.Liabilities[1].EndMinor)

	assert.Equal(t, [2]int64{500, 1700}, [2]int64{b.AssetsStartMinor, b.AssetsEndMinor})
	assert.Equal(t, [2]int64{500, 1700}, [2]int64{b.LiabilitiesStartMinor, b.LiabilitiesEndMinor})
}

func TestResultsGroupsTheYearsMovements(t *testing.T) {
	chart := []ledger.Account{
		acct("sales", "8000", ledger.Revenue, "WOmzNopOlh"),
		acct("cogs", "7000", ledger.CostOfSales, "WKprInkHan"),
		acct("rent", "4300", ledger.Expenses, "WBedHuiHur"),
		acct("bank", "4900", ledger.FinancialIncome, "WFbeRlaRbl"),
		acct("cash", "1000", ledger.LiquidAssets, "BLimKasKas"),
	}
	moves := map[string]int64{"sales": -10000, "cogs": 4000, "rent": 1200, "bank": 50, "cash": 4750}
	r := NewResults(chart, moves)
	keys := func(ls []ResultLine) []Line {
		out := []Line{}
		for _, l := range ls {
			out = append(out, l.Key)
		}
		return out
	}
	assert.Equal(t, []Line{Turnover, Financial}, keys(r.Income))
	assert.Equal(t, int64(10000), r.Income[0].Minor)
	assert.Equal(t, int64(-50), r.Income[1].Minor, "net financial costs show as negative income")
	assert.Equal(t, []Line{CostOfGoods, Housing}, keys(r.Costs))
	assert.Equal(t, int64(4000), r.Costs[0].Minor)
	assert.Equal(t, int64(4750), r.ResultMinor)
}

func TestCapitalStatement(t *testing.T) {
	c := NewCapital(20000, 60000, Movements{Capital: -1000, Deposits: -3000, Withdrawals: 7000})
	assert.Equal(t, Capital{StartMinor: 20000, ProfitMinor: 60000, DepositsMinor: 3000, WithdrawalsMinor: 7000, OtherMinor: 1000, EndMinor: 77000}, c)
}

func TestCorrections(t *testing.T) {
	ok := []Correction{{Description: " Fines ", AmountMinor: 5000}, {Description: "Private car use", AmountMinor: -100}}
	clean, err := CheckCorrections(ok)
	require.NoError(t, err)
	assert.Equal(t, "Fines", clean[0].Description)
	assert.Equal(t, int64(4900), Total(clean))

	_, err = CheckCorrections([]Correction{{Description: " ", AmountMinor: 1}})
	assert.True(t, errors.Is(err, ErrCorrectionDescription))
	_, err = CheckCorrections([]Correction{{Description: strings.Repeat("x", 201), AmountMinor: 1}})
	assert.True(t, errors.Is(err, ErrCorrectionDescription))
	_, err = CheckCorrections([]Correction{{Description: "x", AmountMinor: 0}})
	assert.True(t, errors.Is(err, ErrCorrectionAmount))
	many := make([]Correction, MaxCorrections+1)
	for i := range many {
		many[i] = Correction{Description: "x", AmountMinor: 1}
	}
	_, err = CheckCorrections(many)
	assert.True(t, errors.Is(err, ErrTooManyCorrections))
	clean, err = CheckCorrections(nil)
	require.NoError(t, err)
	assert.Empty(t, clean)
}
