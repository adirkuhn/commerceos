//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestPosting_DocumentsPostAndFollowTheirChanges(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)

	journalRepo := repositories.NewJournalRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	setups := repositories.NewLedgerSetupRepo(gdb)
	settingsRepo := repositories.NewTenantSettingsRepo(gdb)
	invRepo := repositories.NewInvoiceRepo(gdb)
	docRepo := repositories.NewIncomingDocumentRepo(gdb)
	bankRepo := repositories.NewBankingRepo(gdb)
	index := repositories.NewPostingRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	svc := postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox), Entries: journalRepo, Index: index,
		Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: invRepo, Documents: docRepo,
		Bank: bankRepo, Matches: bankRepo, Outbox: outbox,
	})

	var invoiceID, paymentID, txID, vatID, customerID string
	roles := map[ledger.Role]string{}
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))

		// Before the chart is set up, nothing posts.
		ids, err := index.IDs(ctx, posting.SalesInvoice, false)
		require.NoError(t, err)
		assert.Empty(t, ids)

		raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, 'High', 'sales', 2100) RETURNING id`, &vatID, tid)
		raw(`INSERT INTO customers (tenant_id, email, first_name) VALUES (?, 'jan@example.com', 'Jan') RETURNING id`, &customerID, tid)
		inv := &invoices.Invoice{TenantID: tid, Status: invoices.Draft, Currency: "EUR", Language: "en", CustomerID: &customerID,
			BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}, PaymentTermDays: 14,
			Lines: []invoices.Line{{Description: "Carne Seca", QuantityMilli: 2000, UnitPriceMinor: 5000, VATCodeID: &vatID, VATRateBasisPoints: 2100}}}
		require.NoError(t, invRepo.Create(ctx, inv))
		require.NoError(t, inv.Issue("2026-0001", day))
		require.NoError(t, invRepo.Update(ctx, inv))
		invoiceID = inv.ID
		p := invoices.Payment{InvoiceID: inv.ID, PaidOn: day, AmountMinor: 2100}
		require.NoError(t, invRepo.AddPayment(ctx, &p))
		paymentID = p.ID

		owner, err := index.PaymentOwner(ctx, posting.InvoicePayment, paymentID)
		require.NoError(t, err)
		assert.Equal(t, invoiceID, owner)
		return nil
	}))

	// No chart yet: syncing does nothing.
	require.NoError(t, svc.Sync(ctx, posting.SalesInvoice, invoiceID))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		for _, a := range plan {
			roles[a.Role] = a.ID
		}
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: time.Now().UTC()}))

		var accountID, otherID string
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency, ledger_account_id) VALUES (?, 'Main', 'bank', 'EUR', ?) RETURNING id`,
			&accountID, tid, roles[ledger.RoleBank])
		raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency, ledger_account_id) VALUES (?, 'Till', 'cash', 'EUR', ?) RETURNING id`,
			&otherID, tid, roles[ledger.RoleCash])
		in := &banking.Transaction{TenantID: tid, AccountID: accountID, BookingDate: day, AmountMinor: 12000, CounterpartyName: "Jan Voorbeeld",
			Source: banking.SourceManual}
		require.NoError(t, bankRepo.CreateTransaction(ctx, in))
		txID = in.ID
		bp := invoices.Payment{InvoiceID: invoiceID, PaidOn: day, AmountMinor: 10000, BankTransactionID: &in.ID, BankLink: "manual"}
		require.NoError(t, invRepo.AddPayment(ctx, &bp))
		require.NoError(t, bankRepo.AddAllocation(ctx, &banking.Allocation{TenantID: tid, TransactionID: in.ID, AmountMinor: 1500,
			CounterAccountID: &otherID, Via: banking.ViaManual}))

		ids, err := index.IDs(ctx, posting.InvoicePayment, true)
		require.NoError(t, err)
		assert.Equal(t, []string{paymentID}, ids, "the bank payment posts with its transaction")
		return nil
	}))

	n, err := svc.SyncAll(ctx, false)
	require.NoError(t, err)
	assert.Equal(t, 0, n)

	var sale *journal.Entry
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var err error
		sale, err = journalRepo.LatestBySource(ctx, "sales_invoice", invoiceID)
		require.NoError(t, err)
		require.NotNil(t, sale)
		assert.Equal(t, int64(12100), sale.Total())
		require.Len(t, sale.Lines, 3)
		assert.Equal(t, roles[ledger.RoleDebtors], sale.Lines[0].AccountID)
		assert.Equal(t, &customerID, sale.Lines[0].CustomerID)
		assert.Equal(t, &vatID, sale.Lines[1].VATCodeID, "the turnover carries its VAT code")
		assert.Equal(t, &vatID, sale.Lines[2].VATCodeID)

		bank, err := journalRepo.LatestBySource(ctx, "bank_transaction", txID)
		require.NoError(t, err)
		require.NotNil(t, bank)
		var got []int64
		for _, l := range bank.Lines {
			got = append(got, l.AmountMinor)
		}
		assert.Equal(t, []int64{12000, -10000, -1500, -500}, got)
		assert.Equal(t, roles[ledger.RoleCash], bank.Lines[2].AccountID, "a transfer moves money from the other account")
		var mainID string
		require.NoError(t, tx(ctx).Raw(`SELECT id FROM financial_accounts WHERE name = 'Main'`).Scan(&mainID).Error)
		assert.Equal(t, mainID, bank.Source.ParentID, "a transaction is found through its account")

		for _, typ := range posting.SourceTypes() {
			ids, err := index.IDs(ctx, typ, true)
			require.NoError(t, err)
			assert.Empty(t, ids, "%s: everything posted", typ)
		}
		posted, err := index.Posted(ctx, posting.SalesInvoice)
		require.NoError(t, err)
		assert.Equal(t, []string{invoiceID}, posted)

		list, _, err := journalRepo.List(ctx, journal.Filter{SourceType: "sales_invoice", SourceID: invoiceID})
		require.NoError(t, err)
		assert.Len(t, list, 1)

		// A payment removed: its posting is reversed on the next catch-up.
		require.NoError(t, invRepo.DeletePayment(ctx, invoiceID, paymentID))
		return nil
	}))

	n, err = svc.SyncAll(ctx, true, posting.InvoicePayment)
	require.NoError(t, err)
	assert.Equal(t, 0, n)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		e, err := journalRepo.LatestBySource(ctx, "invoice_payment", paymentID)
		require.NoError(t, err)
		require.NotNil(t, e)
		assert.NotEmpty(t, e.ReversedByID)
		list, _, err := journalRepo.List(ctx, journal.Filter{SourceType: "invoice_payment", SourceID: paymentID})
		require.NoError(t, err)
		assert.Len(t, list, 2, "the posting and its reversal")
		pay, err := journalRepo.Get(ctx, e.ID)
		require.NoError(t, err)
		assert.Empty(t, pay.Source.ParentID, "the payment is gone; so is what it belonged to")
		return nil
	}))

	// A problem is kept, counted and cleared.
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Exec(`UPDATE financial_accounts SET currency = 'USD' WHERE name = 'Till'`).Error)
		var usdTx string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO bank_transactions (tenant_id, account_id, booking_date, amount_minor, source)
			SELECT tenant_id, id, ?, -700, 'manual' FROM financial_accounts WHERE name = 'Till' RETURNING id`, day).Scan(&usdTx).Error)
		return nil
	}))
	n, err = svc.SyncAll(ctx, true, posting.BankTransaction)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	n, err = svc.SyncAll(ctx, true, posting.BankTransaction)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	list, err := svc.Problems(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "POSTING_EXCHANGE_RATE_MISSING", list[0].Code)
	assert.Equal(t, 2, list[0].Attempts)
	assert.Equal(t, posting.BankTransaction, list[0].SourceType)
	assert.NotEmpty(t, list[0].ParentID, "found through its account")

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE financial_accounts SET currency = 'EUR' WHERE name = 'Till'`).Error
	}))
	after, err := svc.Retry(ctx, list[0].ID)
	require.NoError(t, err)
	assert.Nil(t, after)

	st, err := svc.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, postingapp.Status{Ledger: true}, st)

	// A catch-up of changed documents looks only at what changed since it
	// was last looked at -- a sync that changed nothing counts too.
	changed := func(typ posting.SourceType) []string {
		var ids []string
		require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
			var err error
			ids, err = index.IDs(ctx, typ, true)
			return err
		}))
		return ids
	}
	assert.Empty(t, changed(posting.SalesInvoice))
	assert.Empty(t, changed(posting.BankTransaction))
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE invoices SET updated_at = NOW() + interval '1 minute' WHERE id = ?`, invoiceID).Error
	}))
	assert.Equal(t, []string{invoiceID}, changed(posting.SalesInvoice), "touched since its check")
	assert.Equal(t, []string{txID}, changed(posting.BankTransaction), "it pays the invoice touched")
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE posting_checks SET checked_at = NOW() + interval '2 minutes'`).Error
	}))
	assert.Empty(t, changed(posting.SalesInvoice), "looked at again")
	before := len(outbox.Events)
	_, err = svc.SyncAll(ctx, true)
	require.NoError(t, err)
	assert.Equal(t, before, len(outbox.Events), "nothing changed, nothing posted")

	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), gdb, func(ctx context.Context) error {
		ids, err := index.Tenants(ctx)
		require.NoError(t, err)
		assert.Contains(t, ids, tid)
		return nil
	}))
}
