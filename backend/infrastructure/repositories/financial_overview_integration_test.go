//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	statementshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/statements"
	"github.com/adirkuhn/commerceos/internal/tenant"

	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// The Today page's money part, wired as in production, shows the same
// figures as the reports: cash is the cash flow's closing balance, the
// result the profit and loss's, what customers owe the ageing's total.
func TestFinancialOverview_Integration_matchesTheReports(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	journalRepo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	jan1 := time.Date(today.Year(), 1, 1, 0, 0, 0, 0, time.UTC)

	acc := map[string]string{}
	var finID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		add := func(key, code, typ string, role any) {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, role, position) VALUES (?, ?, ?, ?, ?, 0) RETURNING id`,
				tid, code, key, typ, role).Scan(&id).Error)
			acc[key] = id
		}
		add("bank", "1100", "liquid_assets", "bank")
		add("debtors", "1300", "current_assets", "debtors")
		add("creditors", "1600", "current_liabilities", "creditors")
		add("sales", "8000", "revenue", "")
		add("rent", "4100", "expenses", "")
		require.NoError(t, tx(ctx).Exec(`INSERT INTO chart_setups (tenant_id) VALUES (?)`, tid).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO tenant_settings (tenant_id, default_currency, language) VALUES (?, 'EUR', 'nl')`, tid).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency, ledger_account_id) VALUES (?, 'Main account', 'bank', 'EUR', ?) RETURNING id`,
			tid, acc["bank"]).Scan(&finID).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO incoming_documents (tenant_id, kind, currency) VALUES (?, 'receipt', 'EUR')`, tid).Error)

		post := func(d time.Time, ls ...journal.Line) {
			require.NoError(t, journalRepo.Insert(ctx, entry(tid, journal.KindManual, d, ls...)))
		}
		post(jan1.AddDate(-1, 0, 0), journal.Line{AccountID: acc["bank"], AmountMinor: 3000}, journal.Line{AccountID: acc["sales"], AmountMinor: -3000})
		post(jan1, journal.Line{AccountID: acc["bank"], AmountMinor: 5000}, journal.Line{AccountID: acc["sales"], AmountMinor: -5000})
		post(today, journal.Line{AccountID: acc["rent"], AmountMinor: 1000}, journal.Line{AccountID: acc["bank"], AmountMinor: -1000})
		return nil
	}))

	outbox := &eventrecordtest.Outbox{}
	reports := statementshandler.NewService(gdb, outbox)
	got, err := statementshandler.NewOverviewService(gdb, outbox, reports).Get(ctx)
	require.NoError(t, err)

	assert.Equal(t, today, got.Today)
	assert.Equal(t, "EUR", got.Currency)
	assert.True(t, got.Ledger)
	assert.Empty(t, got.Unavailable)

	flow, err := reports.CashFlow(ctx, statements.Range{From: jan1, To: today})
	require.NoError(t, err)
	require.NotNil(t, got.Cash)
	assert.Equal(t, flow.Total.Closing, got.Cash.TotalMinor, "cash is the cash flow's closing balance")
	assert.Equal(t, int64(7000), got.Cash.TotalMinor)
	require.Len(t, got.Cash.Accounts, 1)
	assert.Equal(t, finID, got.Cash.Accounts[0].FinancialAccountID)
	assert.Equal(t, "Main account", got.Cash.Accounts[0].Name)

	this, last := statements.Range{From: jan1, To: today}, statements.Range{From: jan1.AddDate(-1, 0, 0), To: today.AddDate(-1, 0, 0)}
	pl, err := reports.ProfitAndLoss(ctx, []statements.Range{this, last})
	require.NoError(t, err)
	require.NotNil(t, got.Profit)
	assert.Equal(t, pl.Result[0], got.Profit.ResultMinor, "the result is the profit and loss's")
	assert.Equal(t, pl.Result[1], got.Profit.CompareResult)
	assert.Equal(t, int64(4000), got.Profit.ResultMinor)
	assert.Equal(t, int64(5000), got.Profit.RevenueMinor)
	assert.Equal(t, int64(3000), got.Profit.CompareRevenue)

	ageing, err := reports.Ageing(ctx, appstatements.Debtors, today)
	require.NoError(t, err)
	require.NotNil(t, got.Receivables)
	assert.Equal(t, ageing.Total, got.Receivables.TotalMinor, "receivables are the ageing's total")

	require.NotNil(t, got.VAT, "the running VAT period is laid out and shown")
	assert.Equal(t, vatreturn.FilingDeadline(got.VAT.Period.End), got.VAT.Deadline)
	assert.Nil(t, got.OSS, "not registered for OSS")

	require.NotNil(t, got.Attention)
	assert.Equal(t, 1, got.Attention.DraftDocuments)
	assert.Equal(t, 0, got.Attention.OpenTransactions)
	assert.Empty(t, got.Attention.MissingRoles)
	assert.Empty(t, outbox.Events, "the overview only reads")
}
