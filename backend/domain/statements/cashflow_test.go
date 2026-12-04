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

var cashChart = []ledger.Account{
	{ID: "bank", Code: "1100", Name: "Bank", Type: ledger.LiquidAssets, Role: ledger.RoleBank, Position: 1},
	{ID: "psp", Code: "1150", Name: "Payment provider", Type: ledger.LiquidAssets, Position: 2},
	{ID: "car", Code: "0300", Name: "Car", Type: ledger.FixedAssets, Position: 3},
	{ID: "deb", Code: "1300", Name: "Debtors", Type: ledger.CurrentAssets, Role: ledger.RoleDebtors, Position: 4},
	{ID: "cred", Code: "1600", Name: "Creditors", Type: ledger.CurrentLiabilities, Role: ledger.RoleCreditors, Position: 5},
	{ID: "vat", Code: "1700", Name: "VAT owed", Type: ledger.CurrentLiabilities, Role: ledger.RoleVATPayable, Position: 6},
	{ID: "loan", Code: "0800", Name: "Loan", Type: ledger.LongTermLiabilities, Position: 7},
	{ID: "susp", Code: "2000", Name: "Suspense", Type: ledger.CurrentLiabilities, Role: ledger.RoleSuspense, Position: 8},
	{ID: "sales", Code: "8000", Name: "Sales", Type: ledger.Revenue, Position: 9},
	{ID: "fees", Code: "4500", Name: "Fees", Type: ledger.Expenses, Position: 10},
}

func on(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func entry(date string, lines ...journal.Line) journal.Entry {
	return journal.Entry{Date: on(date), Lines: lines}
}

func ln(account string, amount int64) journal.Line {
	return journal.Line{AccountID: account, AmountMinor: amount}
}

func TestNewCashFlow_groupsCashByCounterAccount(t *testing.T) {
	r := statements.Range{From: on("2026-01-01"), To: on("2026-03-31")}
	opening := []journal.Balance{bal("bank", 0, 50000, 0), bal("sales", 0, 0, 9999)}
	entries := []journal.Entry{
		entry("2026-01-05", ln("bank", 12100), ln("deb", -12100)),                  // customer pays
		entry("2026-01-06", ln("cred", 6050), ln("bank", -6050)),                   // supplier paid
		entry("2026-01-07", ln("vat", 2100), ln("bank", -2100)),                    // VAT paid
		entry("2026-01-08", ln("bank", -3000), ln("psp", 3000)),                    // own transfer
		entry("2026-01-09", ln("bank", 9700), ln("fees", 300), ln("sales", -10000)), // payout net of a fee
		entry("2026-01-10", ln("car", 20000), ln("bank", -20000)),                  // investing
		entry("2026-01-11", ln("bank", 40000), ln("loan", -40000)),                 // financing
		entry("2026-01-12", ln("bank", 500), ln("susp", -500)),                     // unmatched
		entry("2026-01-13", ln("sales", -100), ln("deb", 100)),                     // no cash: ignored
	}

	cf := statements.NewCashFlow(r, cashChart, opening, entries)

	require.Len(t, cf.Accounts, 2)
	b := cf.Accounts[0]
	assert.Equal(t, "bank", b.AccountID)
	assert.Equal(t, int64(50000), b.Opening)
	assert.Equal(t, int64(50000+12100-6050-2100-3000+9700-20000+40000+500), b.Closing)
	got := map[statements.CashCategory][2]int64{}
	for _, l := range b.Lines {
		got[l.Category] = [2]int64{l.In, l.Out}
	}
	assert.Equal(t, map[statements.CashCategory][2]int64{
		statements.CashCustomers: {12100, 0},
		statements.CashSuppliers: {0, 6050},
		statements.CashVAT:       {0, 2100},
		statements.CashTransfers: {0, 3000},
		statements.CashRevenue:   {10000, 0},
		statements.CashExpenses:  {0, 300},
		statements.CashInvesting: {0, 20000},
		statements.CashFinancing: {40000, 0},
		statements.CashUnmatched: {500, 0},
	}, got)
	assert.Equal(t, b.Closing-b.Opening, b.In-b.Out)

	p := cf.Accounts[1]
	assert.Equal(t, "psp", p.AccountID)
	assert.Equal(t, int64(3000), p.Closing)
	assert.Equal(t, []statements.CashFlowLine{{Category: statements.CashTransfers, In: 3000}}, p.Lines)

	assert.Equal(t, b.Opening+p.Opening, cf.Total.Opening)
	assert.Equal(t, b.Closing+p.Closing, cf.Total.Closing)
	// Transfers between own accounts cancel out in the total.
	for _, l := range cf.Total.Lines {
		if l.Category == statements.CashTransfers {
			assert.Equal(t, l.In, l.Out)
		}
	}
}

func TestNewCashFlow_lineOrderFollowsCategories(t *testing.T) {
	r := statements.Range{From: on("2026-01-01"), To: on("2026-01-31")}
	cf := statements.NewCashFlow(r, cashChart, nil, []journal.Entry{
		entry("2026-01-02", ln("bank", -100), ln("fees", 100)),
		entry("2026-01-03", ln("bank", 200), ln("deb", -200)),
	})
	require.Len(t, cf.Accounts, 1)
	assert.Equal(t, []statements.CashFlowLine{
		{Category: statements.CashCustomers, In: 200},
		{Category: statements.CashExpenses, Out: 100},
	}, cf.Accounts[0].Lines)
}

func TestNewCashFlow_twoCashLinesWithCounterLines(t *testing.T) {
	// A payout: the provider's gross leaves it, the net reaches the bank,
	// the fee is a cost.
	r := statements.Range{From: on("2026-01-01"), To: on("2026-01-31")}
	cf := statements.NewCashFlow(r, cashChart, []journal.Balance{bal("psp", 0, 10000, 0)}, []journal.Entry{
		entry("2026-01-02", ln("bank", 9700), ln("fees", 300), ln("psp", -10000)),
	})
	require.Len(t, cf.Accounts, 2)
	for _, a := range cf.Accounts {
		assert.Equal(t, a.Closing-a.Opening, a.In-a.Out, a.AccountID)
	}
	assert.Equal(t, int64(9700), cf.Accounts[0].Closing)
	assert.Equal(t, int64(0), cf.Accounts[1].Closing)
	var fee int64
	for _, l := range cf.Total.Lines {
		if l.Category == statements.CashExpenses {
			fee = l.Out
		}
	}
	assert.Equal(t, int64(300), fee)
}

func TestNewCashFlow_accountWithOpeningOnlyIsListed(t *testing.T) {
	r := statements.Range{From: on("2026-01-01"), To: on("2026-01-31")}
	cf := statements.NewCashFlow(r, cashChart, []journal.Balance{bal("psp", 0, 700, 0)}, nil)
	require.Len(t, cf.Accounts, 1)
	assert.Equal(t, int64(700), cf.Accounts[0].Opening)
	assert.Equal(t, int64(700), cf.Accounts[0].Closing)
	assert.Empty(t, cf.Accounts[0].Lines)
}
