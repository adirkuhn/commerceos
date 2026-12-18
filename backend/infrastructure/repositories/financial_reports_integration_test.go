//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The financial reports read the real journal: the cash flow closes on
// the bank's ledger balance, revenue and costs over time add up to the
// profit and loss, VAT by code to the VAT return's boxes, and the party
// report finds its customers' and suppliers' names.
func TestFinancialReports_Integration_tieToTheBooks(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	journalRepo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	acc := map[string]string{}
	codes := map[string]string{}
	var customerID, supplierID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		add := func(key, code, typ string, role any, pos int) {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, role, position) VALUES (?, ?, ?, ?, ?, ?) RETURNING id`,
				tid, code, key, typ, role, pos).Scan(&id).Error)
			acc[key] = id
		}
		add("bank", "1100", "liquid_assets", "bank", 1)
		add("debtors", "1300", "current_assets", "debtors", 2)
		add("creditors", "1600", "current_liabilities", "creditors", 3)
		add("payable", "1610", "current_liabilities", "vat_payable", 4)
		add("input", "1620", "current_assets", "input_vat", 5)
		add("sales", "8000", "revenue", "", 6)
		add("rent", "4100", "expenses", "", 7)
		for key, def := range map[string][2]string{"sales_high": {"sales", `["1a"]`}, "purchase_high": {"purchase", `["5b"]`}} {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, active, position)
				VALUES (?, ?, ?, ?, 2100, ?::jsonb, TRUE, 0) RETURNING id`, tid, key, key, def[0], def[1]).Scan(&id).Error)
			codes[key] = id
		}
		require.NoError(t, tx(ctx).Raw(`INSERT INTO customers (tenant_id, email, first_name, last_name) VALUES (?, 'jan@example.com', 'Jan', 'Voorbeeld') RETURNING id`,
			tid).Scan(&customerID).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Beispiel GmbH') RETURNING id`, tid).Scan(&supplierID).Error)

		high, pin := codes["sales_high"], codes["purchase_high"]
		post := func(src string, d time.Time, ls ...journal.Line) {
			e := entry(tid, journal.KindManual, d, ls...)
			if src != "" {
				e.Kind = journal.KindAuto
				e.Source = &journal.Source{Type: src, ID: uuid.NewString(), Version: 1}
			}
			require.NoError(t, journalRepo.Insert(ctx, e))
		}
		// Before the period: money in the bank.
		post("", time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), journal.Line{AccountID: acc["bank"], AmountMinor: 5000}, journal.Line{AccountID: acc["sales"], AmountMinor: -5000})
		// January: an invoice and its payment.
		post("invoice", jday(1, 10), journal.Line{AccountID: acc["debtors"], AmountMinor: 12100, CustomerID: &customerID},
			journal.Line{AccountID: acc["sales"], AmountMinor: -10000, VATCodeID: &high}, journal.Line{AccountID: acc["payable"], AmountMinor: -2100, VATCodeID: &high})
		post("invoice_payment", jday(1, 20), journal.Line{AccountID: acc["bank"], AmountMinor: 12100},
			journal.Line{AccountID: acc["debtors"], AmountMinor: -12100, CustomerID: &customerID})
		// February: a purchase and its payment.
		post("incoming_document", jday(2, 5), journal.Line{AccountID: acc["rent"], AmountMinor: 1000, VATCodeID: &pin},
			journal.Line{AccountID: acc["input"], AmountMinor: 210, VATCodeID: &pin}, journal.Line{AccountID: acc["creditors"], AmountMinor: -1210, SupplierID: &supplierID})
		post("incoming_payment", jday(2, 25), journal.Line{AccountID: acc["creditors"], AmountMinor: 1210, SupplierID: &supplierID},
			journal.Line{AccountID: acc["bank"], AmountMinor: -1210})
		return tx(ctx).Exec(`INSERT INTO tenant_settings (tenant_id, default_currency, language) VALUES (?, 'EUR', 'nl')`, tid).Error
	}))

	reports := repositories.NewFinancialReportsRepo(gdb)
	svc := appstatements.NewService(appstatements.Deps{DB: gdb, Journal: journalRepo, Chart: repositories.NewLedgerRepo(gdb),
		Setup: repositories.NewLedgerSetupRepo(gdb), Codes: repositories.NewVATCodeRepo(gdb), Reports: reports,
		Settings: repositories.NewTenantSettingsRepo(gdb), Outbox: &eventrecordtest.Outbox{}})
	q1 := statements.Range{From: jday(1, 1), To: jday(3, 31)}

	cf, err := svc.CashFlow(ctx, q1)
	require.NoError(t, err)
	require.Len(t, cf.Accounts, 1)
	end := jday(3, 31)
	var tb []journal.Balance
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		tb, err = journalRepo.TrialBalance(ctx, nil, &end, nil)
		return err
	}))
	for _, b := range tb {
		if b.AccountID == acc["bank"] {
			assert.Equal(t, b.ClosingMinor(), cf.Accounts[0].Closing, "the cash flow closes on the bank's ledger balance")
		}
	}
	assert.Equal(t, int64(5000), cf.Accounts[0].Opening)
	assert.Equal(t, []statements.CashFlowLine{{Category: statements.CashCustomers, In: 12100}, {Category: statements.CashSuppliers, Out: 1210}},
		cf.Accounts[0].Lines)

	tr, err := svc.Trend(ctx, q1, statements.Month, true)
	require.NoError(t, err)
	pl, err := svc.ProfitAndLoss(ctx, []statements.Range{q1})
	require.NoError(t, err)
	var sum int64
	for i := range tr.Buckets {
		sum += tr.Result[i]
	}
	assert.Equal(t, pl.Result[0], sum, "the months add up to the profit and loss")
	assert.Equal(t, int64(9000), sum)
	assert.Equal(t, []int64{10000, -1000, 0, 0, 0, 0}, tr.Result, "January's sale, February's rent, nothing a year before")

	byCode, err := svc.VATByCode(ctx, q1)
	require.NoError(t, err)
	require.Len(t, byCode.Rows, 2)
	assert.Equal(t, int64(2100), byCode.Owed)
	assert.Equal(t, int64(210), byCode.Reclaim)
	var moves []statements.VATMovement
	var boxes []vatreturn.Row
	var codeList []vat.Code
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		if moves, err = reports.VATMovements(ctx, q1.From, q1.To); err != nil {
			return err
		}
		if codeList, err = repositories.NewVATCodeRepo(gdb).List(ctx); err != nil {
			return err
		}
		boxes, err = repositories.NewVATReturnRepo(gdb).Rows(ctx, q1.From, q1.To)
		return err
	}))
	own := statements.ReturnRows(codeList, moves)
	assert.Equal(t, vatreturn.Compute(boxes), vatreturn.Compute(own), "VAT by code adds up to the return's boxes")

	custs, err := svc.Parties(ctx, statements.CustomerRevenue, q1)
	require.NoError(t, err)
	require.Len(t, custs.Parties, 1)
	assert.Equal(t, "Jan Voorbeeld", custs.Parties[0].Name)
	assert.Equal(t, int64(10000), custs.Parties[0].Amount)
	require.Len(t, custs.Parties[0].Documents, 1)
	assert.Equal(t, "invoice", custs.Parties[0].Documents[0].Type)

	supps, err := svc.Parties(ctx, statements.SupplierCosts, q1)
	require.NoError(t, err)
	require.Len(t, supps.Parties, 1)
	assert.Equal(t, "Beispiel GmbH", supps.Parties[0].Name)
	assert.Equal(t, int64(1000), supps.Parties[0].Amount)
}
