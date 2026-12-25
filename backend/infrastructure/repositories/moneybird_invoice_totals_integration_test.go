//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	journalapp "github.com/adirkuhn/commerceos/application/journal"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #301, the invoices imported already: two made-up sales of 4 x 1.3625
// incl. 21%, 5.45 in Moneybird, imported as 4 x 1.36 = 5.44 before the
// fix -- one paid 5.45 (a cent paid too much), one paid 3.00 in part. The
// check lists both, applying it corrects them in place and posts them
// again, and debtors in the ledger stay the sum of what is open, but for
// the two cents corrected. A second check lists nothing.
func TestMoneybirdInvoiceTotals_CorrectsImportedInvoicesAndTheirEntries(t *testing.T) {
	t.Parallel()
	record := func(id, number, paid string) string {
		return `{"id": ` + id + `, "contact_id": 30, "invoice_id": "` + number + `", "state": "open", "invoice_date": "2026-11-02", "currency": "EUR",
		  "prices_are_incl_tax": true, "total_price_excl_tax": "4.5", "total_price_incl_tax": "5.45",
		  "details": [{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "4.0", "description": "Coffee", "price": "1.3625",
		               "total_price_excl_tax_with_discount": "4.504132231404958677685950413"}],
		  "tax_totals": [{"tax_rate_id": 21, "taxable_amount": "4.5", "tax_amount": "0.95"}],
		  "payments": [{"id": ` + id + `1, "payment_date": "2026-11-10", "price": "` + paid + `"}]}`
	}
	srv := standInBooks(t, standInBooksOptions{Synced: map[string][]string{
		"sales_invoices":      {record("10", "MB-0001", "5.45"), record("11", "MB-0002", "3.0")},
		"financial_mutations": {},
	}})
	defer srv.Close()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s := newImportShop(t, srv, now)
	_, err := s.svc.Start(s.ctx, "good-token", "100")
	require.NoError(t, err)
	require.NoError(t, s.svc.RunDue(context.Background()))
	paidID := s.value(`SELECT id FROM invoices WHERE number = 'MB-0001'`)
	partID := s.value(`SELECT id FROM invoices WHERE number = 'MB-0002'`)
	ownID := s.value(`INSERT INTO invoices (tenant_id, status, number, currency, language, prices_include_tax, issue_date, due_date, payment_term_days,
		bill_to_name, created_at, updated_at) VALUES (current_setting('app.current_tenant')::uuid, 'issued', '2026-0001', 'EUR', 'en', TRUE,
		'2026-11-02', '2026-11-16', 14, 'Example Shop B.V.', now(), now()) RETURNING id`)
	// As the import brought them in before the fix.
	for _, id := range []string{paidID, partID} {
		s.value(`UPDATE invoice_lines SET net_minor = NULL, vat_minor = NULL, unit_price_minor = 136 WHERE invoice_id = ? RETURNING invoice_id`, id)
	}

	db := s.db
	invRepo := repositories.NewInvoiceRepo(db)
	journalRepo, ledgerRepo := repositories.NewJournalRepo(db), repositories.NewLedgerRepo(db)
	poster := postingapp.NewService(postingapp.Deps{
		DB: db, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(db), s.outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(db), Chart: ledgerRepo, Setups: repositories.NewLedgerSetupRepo(db),
		Settings: repositories.NewTenantSettingsRepo(db), Invoices: invRepo, Documents: repositories.NewIncomingDocumentRepo(db),
		Bank: repositories.NewBankingRepo(db), Matches: repositories.NewBankingRepo(db), Outbox: s.outbox,
	})
	_, err = poster.SyncAll(s.ctx, false)
	require.NoError(t, err)

	read := func(id string) *invoices.Invoice {
		var inv *invoices.Invoice
		require.NoError(t, tenant.WithTenant(s.ctx, db, func(ctx context.Context) error {
			inv, err = invRepo.Get(ctx, id)
			return err
		}))
		return inv
	}
	debtors := s.value(`SELECT id FROM ledger_accounts WHERE role = ?`, string(ledger.RoleDebtors))
	ledgerDebtors := func() int64 {
		return int64(s.count(`SELECT COALESCE(sum(amount_minor), 0) FROM journal_lines WHERE ledger_account_id = ?`, debtors))
	}
	open := func() int64 { return read(paidID).Settlement(now).Balance + read(partID).Settlement(now).Balance }
	require.Equal(t, int64(544), read(paidID).Totals().Gross, "the fixture: a cent short")
	require.Equal(t, int64(-1+244), open())
	require.Equal(t, open(), ledgerDebtors(), "debtors are what is open")

	check, err := s.svc.CheckInvoiceTotals(s.ctx, "", 0)
	require.NoError(t, err)
	assert.True(t, check.Connected)
	assert.Equal(t, 2, check.Total)
	require.Len(t, check.Cases, 2, "%+v", check.Cases)
	for _, c := range check.Cases {
		assert.Equal(t, mbimport.TotalCorrect, c.Status, c.Number)
		assert.Equal(t, int64(1), c.Difference(), c.Number)
	}
	assert.Equal(t, int64(544), read(paidID).Totals().Gross, "a check changes nothing")

	done, err := s.svc.CorrectInvoiceTotals(s.ctx, []string{paidID, partID, ownID})
	require.NoError(t, err)
	require.Len(t, done.Cases, 2)
	for _, c := range done.Cases {
		require.Empty(t, c.Error)
		assert.True(t, c.Applied, c.Number)
	}
	assert.Contains(t, s.outbox.Subjects(), "invoices.invoice.import_corrected")
	// The consumer posts each again (journal_posting_consumer).
	for _, id := range []string{paidID, partID} {
		require.NoError(t, poster.Sync(s.ctx, posting.SalesInvoice, id))
	}

	paid := read(paidID)
	assert.Equal(t, "MB-0001", paid.Number, "the same invoice")
	assert.Equal(t, int64(545), paid.Totals().Gross)
	assert.Equal(t, int64(450), paid.Totals().Net)
	assert.Equal(t, int64(95), paid.Totals().VAT)
	assert.Equal(t, invoices.StatePaid, paid.Settlement(now).State, "paid, not a cent open or paid too much")
	assert.Len(t, paid.Payments, 1)
	assert.NotNil(t, paid.File, "its original stays")
	assert.Equal(t, int64(245), read(partID).Settlement(now).Balance, "really paid in part: open for the right amount")
	assert.Equal(t, int64(0+245), open())
	assert.Equal(t, open(), ledgerDebtors(), "debtors are what is open, the two cents corrected")
	assert.Zero(t, s.count(`SELECT COALESCE(sum(amount_minor), 0) FROM journal_lines`), "the journal balances")
	assert.Zero(t, s.count(`SELECT count(*) FROM invoices WHERE credits_invoice_id IS NOT NULL`), "no credit note")

	again, err := s.svc.CheckInvoiceTotals(s.ctx, "", 0)
	require.NoError(t, err)
	assert.Empty(t, again.Cases, "nothing left")
	twice, err := s.svc.CorrectInvoiceTotals(s.ctx, []string{paidID, partID})
	require.NoError(t, err)
	assert.Empty(t, twice.Cases, "run twice: nothing more")

	// Without Moneybird, the shop types the PDF's total.
	s.value(`UPDATE invoice_lines SET net_minor = NULL, vat_minor = NULL, unit_price_minor = 136 WHERE invoice_id = ? RETURNING invoice_id`, partID)
	_, err = s.svc.RemoveToken(s.ctx)
	require.NoError(t, err)
	off, err := s.svc.CheckInvoiceTotals(s.ctx, "", 0)
	require.NoError(t, err)
	assert.False(t, off.Connected)
	require.Len(t, off.Cases, 1)
	assert.Equal(t, mbimport.TotalNotConnected, off.Cases[0].Status)
	typed, err := s.svc.TypeInvoiceTotal(s.ctx, partID, 545, nil)
	require.NoError(t, err)
	assert.True(t, typed.Applied)
	assert.Equal(t, int64(545), read(partID).Totals().Gross)
	_, err = s.svc.TypeInvoiceTotal(s.ctx, ownID, 545, nil)
	assert.ErrorIs(t, err, appmb.ErrInvoiceNotImported, "an invoice made here is never touched")
}
