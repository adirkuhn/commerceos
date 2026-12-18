//go:build integration

package repositories_test

import (
	"context"
	"encoding/xml"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The reports read the real journal: the balance sheet ties to the trial
// balance, the profit and loss result is what the year's closing entry
// moves, and the audit file carries the year with its opening balance.
func TestStatements_Integration_reportsTieToTheJournal(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	journalRepo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)
	var capital, result, yearID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position) VALUES (?, '0500', 'Capital', 'equity', 5) RETURNING id`, tid).Scan(&capital).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, role, position) VALUES (?, '0900', 'Result', 'equity', 'result', 6) RETURNING id`, tid).Scan(&result).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO financial_years (tenant_id, start_date, end_date) VALUES (?, '2025-01-01', '2025-12-31'), (?, '2026-01-01', '2026-12-31') RETURNING id`, tid, tid).Scan(&yearID).Error)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO tenant_settings (tenant_id, default_currency, language) VALUES (?, 'EUR', 'nl')`, tid).Error)
		post := func(kind journal.Kind, d time.Time, ls ...journal.Line) {
			require.NoError(t, journalRepo.Insert(ctx, entry(tid, kind, d, ls...)))
		}
		post(journal.KindManual, time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), journal.Line{AccountID: c.bank, AmountMinor: 500}, journal.Line{AccountID: c.sales, AmountMinor: -500})
		post(journal.KindManual, jday(1, 2), journal.Line{AccountID: c.bank, AmountMinor: 1000}, journal.Line{AccountID: capital, AmountMinor: -1000})
		post(journal.KindManual, jday(3, 10), journal.Line{AccountID: c.bank, AmountMinor: 12100}, journal.Line{AccountID: c.sales, AmountMinor: -10000},
			journal.Line{AccountID: c.vat, AmountMinor: -2100})
		post(journal.KindManual, jday(4, 1), journal.Line{AccountID: c.rent, AmountMinor: 400}, journal.Line{AccountID: c.bank, AmountMinor: -400})
		post(journal.KindClosing, jday(12, 31), journal.Line{AccountID: c.sales, AmountMinor: 10000}, journal.Line{AccountID: c.rent, AmountMinor: -400},
			journal.Line{AccountID: result, AmountMinor: -9600})
		return nil
	}))
	var years []struct{ ID string }
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT id FROM financial_years WHERE start_date = '2026-01-01'`).Scan(&years).Error
	}))
	require.Len(t, years, 1)
	yearID = years[0].ID

	out := &eventrecordtest.Outbox{}
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	svc := appstatements.NewService(appstatements.Deps{DB: gdb, Journal: journalRepo, Chart: ledgerRepo, Setup: repositories.NewLedgerSetupRepo(gdb),
		Years: repositories.NewPeriodsRepo(gdb), Invoices: repositories.NewInvoiceRepo(gdb), Incoming: repositories.NewIncomingDocumentRepo(gdb),
		Codes: repositories.NewVATCodeRepo(gdb), Profile: repositories.NewCompanyProfileRepo(gdb), Settings: repositories.NewTenantSettingsRepo(gdb), Outbox: out})

	pl, err := svc.ProfitAndLoss(ctx, []statements.Range{{From: jday(1, 1), To: jday(12, 31)}})
	require.NoError(t, err)
	assert.Equal(t, []int64{9600}, pl.Result, "the year's closing entry is left out")
	assert.Equal(t, []int64{10000}, pl.GrossMargin, "rent is not a cost of sales")

	yearEnd, mid := jday(12, 31), jday(6, 30)
	bs, err := svc.BalanceSheet(ctx, []time.Time{yearEnd, mid})
	require.NoError(t, err)
	assert.True(t, bs.Balanced())
	assert.Equal(t, []int64{13200, 13200}, bs.TotalAssets)
	assert.Equal(t, []int64{500, 10100}, bs.Result, "after closing only last year's result is left open")
	var resultRow []int64
	for _, s := range bs.Liabilities {
		for _, g := range s.Groups {
			for _, r := range g.Rows {
				if r.AccountID == result {
					resultRow = r.Amounts
				}
			}
		}
	}
	assert.Equal(t, []int64{9600, 0}, resultRow, "the closing entry's result is in equity")

	var tb []journal.Balance
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		tb, err = journalRepo.TrialBalance(ctx, nil, &yearEnd, nil)
		return err
	}))
	closing := map[string]int64{}
	for _, b := range tb {
		closing[b.AccountID] = b.ClosingMinor()
	}
	assert.Equal(t, closing[c.bank], bs.Assets[0].Groups[0].Rows[0].Amounts[0], "the balance sheet ties to the trial balance")
	assert.Equal(t, -closing[c.sales]-closing[c.rent], bs.Result[0])

	data, _, err := svc.AuditFile(ctx, yearID, "nl")
	require.NoError(t, err)
	var f struct {
		Opening []struct {
			AccID string `xml:"accID"`
			Amnt  string `xml:"amnt"`
			Tp    string `xml:"amntTp"`
		} `xml:"company>openingBalance>obLine"`
		Lines int `xml:"company>transactions>linesCount"`
	}
	require.NoError(t, xml.Unmarshal(data, &f))
	require.Len(t, f.Opening, 2)
	assert.Equal(t, "1100", f.Opening[0].AccID)
	assert.Equal(t, "0900", f.Opening[1].AccID, "last year's result opens on the result account")
	assert.Equal(t, "5.00", f.Opening[1].Amnt)
	assert.Equal(t, 2+3+2+3, f.Lines)
	assert.Len(t, out.Events, 1)
}
