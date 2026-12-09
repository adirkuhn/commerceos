package statements_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/statements"
)

var chart = []ledger.Account{
	{ID: "bank", Code: "1100", Name: "Bank", Type: ledger.LiquidAssets, Taxonomy: "BLimBan", Position: 1},
	{ID: "deb", Code: "1300", Name: "Debtors", Type: ledger.CurrentAssets, Taxonomy: "BVorDeb", Position: 2},
	{ID: "cap", Code: "0500", Name: "Capital", Type: ledger.Equity, Position: 3},
	{ID: "vat", Code: "1600", Name: "VAT owed", Type: ledger.CurrentLiabilities, Position: 4},
	{ID: "sales", Code: "8000", Name: "Sales", Type: ledger.Revenue, Taxonomy: "WOmzNet", Position: 5},
	{ID: "cogs", Code: "7000", Name: "Cost of sales", Type: ledger.CostOfSales, Position: 6},
	{ID: "rent", Code: "4100", Name: "Rent", Type: ledger.Expenses, Position: 7},
	{ID: "empty", Code: "4200", Name: "Nothing", Type: ledger.Expenses, Position: 8},
}

// headings knows two of the chart's codes.
func headings(code string) (statements.Heading, bool) {
	switch code {
	case "BLimBan", "BVorDeb":
		return statements.Heading{Code: code[:4], Name: "Heading " + code[:4]}, true
	case "WOmzNet":
		return statements.Heading{Code: "WOmz", Name: "Netto-omzet"}, true
	}
	return statements.Heading{}, false
}

func bal(id string, opening, debit, credit int64) journal.Balance {
	return journal.Balance{AccountID: id, OpeningMinor: opening, DebitMinor: debit, CreditMinor: credit}
}

// now: capital 1000 in, sales 3000 (+630 VAT) half paid, rent 400, cogs 1200.
var now = []journal.Balance{
	bal("bank", 0, 1000+1815, 400+1200), bal("deb", 0, 3630, 1815), bal("cap", 0, 0, 1000),
	bal("vat", 0, 0, 630), bal("sales", 0, 0, 3000), bal("cogs", 0, 1200, 0), bal("rent", 0, 400, 0),
}

var before = []journal.Balance{bal("bank", 0, 1000, 0), bal("cap", 0, 0, 1000)}

func TestBalanceSheet_balancesWithTheResult(t *testing.T) {
	d := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	bs := statements.NewBalanceSheet([]time.Time{d}, chart, headings, now)

	require.Len(t, bs.Assets, 2)
	assert.Equal(t, ledger.CurrentAssets, bs.Assets[0].Type, "in the order of the types")
	assert.Equal(t, ledger.LiquidAssets, bs.Assets[1].Type)
	assert.Equal(t, []int64{1815}, bs.Assets[0].Totals)
	require.Len(t, bs.Assets[1].Groups, 1)
	assert.Equal(t, "BLim", bs.Assets[1].Groups[0].Heading.Code)
	assert.Equal(t, []int64{1215}, bs.Assets[1].Groups[0].Rows[0].Amounts)
	assert.Equal(t, "BLimBan", bs.Assets[1].Groups[0].Rows[0].Taxonomy, "the scheme code, to sort by")

	require.Len(t, bs.Liabilities, 2)
	assert.Equal(t, ledger.Equity, bs.Liabilities[0].Type)
	assert.Equal(t, []int64{1000}, bs.Liabilities[0].Totals, "credits show as positive")
	assert.Equal(t, []string{""}, []string{bs.Liabilities[0].Groups[0].Heading.Code}, "no heading without a taxonomy")
	assert.Equal(t, []int64{1400}, bs.Result, "sales 3000 less costs 1600")
	assert.Equal(t, []int64{3030}, bs.TotalAssets)
	assert.Equal(t, []int64{3030}, bs.TotalLiabilities, "equity and liabilities with the result")
	assert.True(t, bs.Balanced())
}

func TestBalanceSheet_comparesTwoDates(t *testing.T) {
	d, c := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	bs := statements.NewBalanceSheet([]time.Time{d, c}, chart, headings, now, before)
	assert.Equal(t, []time.Time{d, c}, bs.Dates)
	assert.Equal(t, []int64{3030, 1000}, bs.TotalAssets)
	assert.Equal(t, []int64{1400, 0}, bs.Result)
	debtors := bs.Assets[0].Groups[0].Rows[0]
	assert.Equal(t, "deb", debtors.AccountID)
	assert.Equal(t, []int64{1815, 0}, debtors.Amounts, "an account only on one date shows zero on the other")
	assert.True(t, bs.Balanced())
}

func TestProfitAndLoss_resultAndGrossMargin(t *testing.T) {
	from, to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	pl := statements.NewProfitAndLoss([]statements.Range{{From: from, To: to}}, chart, headings, now)

	require.Len(t, pl.Sections, 3, "only types with amounts")
	assert.Equal(t, ledger.Revenue, pl.Sections[0].Type)
	assert.Equal(t, []int64{3000}, pl.Sections[0].Totals, "revenue shows as positive")
	assert.Equal(t, "WOmz", pl.Sections[0].Groups[0].Heading.Code)
	assert.Equal(t, []int64{1200}, pl.Sections[1].Totals, "costs show as positive")
	assert.Equal(t, []int64{1800}, pl.GrossMargin)
	assert.Equal(t, []int64{1400}, pl.Result)
	for _, s := range pl.Sections {
		for _, g := range s.Groups {
			for _, r := range g.Rows {
				assert.NotEqual(t, "empty", r.AccountID, "accounts without amounts are left out")
				assert.NotEqual(t, "bank", r.AccountID, "balance sheet accounts are left out")
			}
		}
	}
}

func TestProfitAndLoss_aLossIsNegative(t *testing.T) {
	r := statements.Range{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)}
	pl := statements.NewProfitAndLoss([]statements.Range{r, r}, chart, headings,
		[]journal.Balance{bal("rent", 0, 500, 0), bal("sales", 0, 0, 100)}, []journal.Balance{bal("sales", 0, 50, 0)})
	assert.Equal(t, []int64{-400, -50}, pl.Result)
	assert.Equal(t, []int64{100, -50}, pl.Sections[0].Totals, "a net debit on revenue shows as negative")
}
