//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// row adds a statement row of the Main account from a counterparty.
func (s *payoutShop) row(t *testing.T, on string, amount int64, name, desc string) string {
	t.Helper()
	d, err := time.Parse(time.DateOnly, on)
	require.NoError(t, err)
	r := &banking.Transaction{TenantID: s.tid, AccountID: s.bankID, BookingDate: d, AmountMinor: amount, Source: banking.SourceManual,
		CounterpartyName: name, Description: desc}
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error { return s.repo.CreateTransaction(ctx, r) }))
	return r.ID
}

// invoice issues a sales invoice of amount to Example Buyer, issued on
// the day, due two weeks later.
func (s *payoutShop) invoice(t *testing.T, number, on string, amount int64) string {
	t.Helper()
	var id string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', ?, 'EUR', 'en', 'Example Buyer', ?::date, ?::date + 14) RETURNING id`, s.tid, number, on, on).Scan(&id).Error)
		return tx(ctx).Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			VALUES (?, ?, 1, 'Tea', 1000, ?, 0)`, s.tid, id, amount).Error
	}))
	return id
}

func (s *payoutShop) searching() *bankingapp.Service { return s.svc.WithPaymentSearch(s.repo) }

func resultIDs(list []banking.FoundTransaction) []string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = x.ID
	}
	return out
}

// journalOf is what was booked for a transaction and the payment it made:
// per entry kind, account and amount.
func (s *payoutShop) journalOf(t *testing.T, ids ...string) []string {
	t.Helper()
	_, err := s.post.SyncAll(s.ctx, false)
	require.NoError(t, err)
	var rows []struct {
		SourceType      string
		LedgerAccountID string
		AmountMinor     int64
	}
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT e.source_type, l.ledger_account_id, l.amount_minor FROM journal_entries e
			JOIN journal_lines l ON l.entry_id = e.id WHERE e.source_id::text IN ?`, ids).Scan(&rows).Error
	}))
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = fmt.Sprintf("%s %s %d", r.SourceType, r.LedgerAccountID, r.AmountMinor)
	}
	sort.Strings(out)
	return out
}

// #269: from an unpaid invoice, the customer's payment comes first and
// best; linking it from there books exactly what matching it from the
// transaction books.
func TestPaymentSearch_Integration_LinkFromTheInvoiceIsTheBankSidesMatch(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	svc := s.searching()
	fromDoc := s.invoice(t, "2026-0042", "2026-11-02", 4210)
	fromBank := s.invoice(t, "2026-0043", "2026-11-02", 4210)
	s.row(t, "2026-11-04", 4210, "Someone Else", "groceries")
	paid := s.row(t, "2026-11-05", 4210, "Example Buyer", "thanks")
	other := s.row(t, "2026-11-05", 4210, "Northwind Traders", "invoice 2026 0043")
	s.row(t, "2026-11-05", -4210, "Example Buyer", "money out")
	old := s.row(t, "2019-05-02", 1500, "Market", "Deposit for the market stall")

	got, err := svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{InvoiceID: fromDoc})
	require.NoError(t, err)
	require.NotEmpty(t, got.Suggestions)
	assert.Equal(t, paid, got.Suggestions[0].ID)
	assert.True(t, got.Suggestions[0].Best)
	assert.Equal(t, "Main", got.Suggestions[0].AccountName)
	assert.Equal(t, 4, got.Total, "money in only, every date")

	found, err := svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{InvoiceID: fromDoc, Text: "market-stall"})
	require.NoError(t, err)
	assert.Equal(t, []string{old}, resultIDs(found.Results))
	found, err = svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{InvoiceID: fromDoc, Text: "2026-0043"})
	require.NoError(t, err)
	assert.Equal(t, []string{other}, resultIDs(found.Results), "a number however it is spaced")
	lo, hi := int64(1000), int64(2000)
	found, err = svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{InvoiceID: fromDoc, AmountMin: &lo, AmountMax: &hi})
	require.NoError(t, err)
	assert.Equal(t, []string{old}, resultIDs(found.Results))
	from, to := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	found, err = svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{InvoiceID: fromDoc, From: &from, To: &to, PerPage: 1, Page: 2})
	require.NoError(t, err)
	assert.Equal(t, 2, found.Total)
	assert.Len(t, found.Results, 1)

	before := len(s.outbox.Events)
	a, err := svc.Link(s.ctx, paid, bankingapp.LinkInput{InvoiceID: fromDoc, AmountMinor: min(got.Target.OpenMinor, got.Suggestions[0].OpenMinor())})
	require.NoError(t, err)
	docEvents := subjects(s.outbox.Events[before:])
	before = len(s.outbox.Events)
	b, err := svc.Link(s.ctx, other, bankingapp.LinkInput{InvoiceID: fromBank})
	require.NoError(t, err)
	assert.Equal(t, docEvents, subjects(s.outbox.Events[before:]), "the same events")
	assert.Equal(t, a.Payments[0].AmountMinor, b.Payments[0].AmountMinor)
	assert.Equal(t, a.Payments[0].Via, b.Payments[0].Via)

	docJournal := s.journalOf(t, paid, a.Payments[0].PaymentID)
	require.NotEmpty(t, docJournal)
	assert.Equal(t, docJournal, s.journalOf(t, other, b.Payments[0].PaymentID), "the same journal lines")

	// Matched in full now: listed with nothing left, refused.
	got, err = svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{InvoiceID: s.invoice(t, "2026-0044", "2026-11-02", 4210)})
	require.NoError(t, err)
	assert.NotContains(t, resultIDs(foundOf(got.Suggestions)), paid)
	for _, r := range got.Results {
		if r.ID == paid {
			assert.Zero(t, r.OpenMinor())
		}
	}
	_, err = svc.Link(s.ctx, paid, bankingapp.LinkInput{InvoiceID: got.Target.ID, AmountMinor: 4210})
	assert.ErrorIs(t, err, banking.ErrLinkTooMuch)
}

func foundOf(list []banking.TransactionSuggestion) []banking.FoundTransaction {
	out := make([]banking.FoundTransaction, len(list))
	for i, x := range list {
		out[i] = x.FoundTransaction
	}
	return out
}

func subjects(evs []eventrecordtest.Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Subject
	}
	return out
}

// A payment typed in on the invoice is linked, not added again; the
// incoming document goes by money out.
func TestPaymentSearch_Integration_WaitingPaymentAndIncomingDocument(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	svc := s.searching()
	inv := s.invoice(t, "2026-0050", "2026-10-01", 4210)
	var typed, docID string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		raw(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor) VALUES (?, ?, '2026-10-02', 4210) RETURNING id`, &typed, s.tid, inv)
		var supplierID string
		raw(`INSERT INTO suppliers (tenant_id, name) VALUES (?, 'Example Cloud Ltd') RETURNING id`, &supplierID, s.tid)
		raw(`INSERT INTO incoming_documents (tenant_id, kind, status, supplier_id, reference, document_date, currency)
			VALUES (?, 'purchase_invoice', 'booked', ?, 'INV-55821', '2026-11-02', 'EUR') RETURNING id`, &docID, s.tid, supplierID)
		return tx(ctx).Exec(`INSERT INTO incoming_document_lines (tenant_id, document_id, position, description, quantity_milli, unit_price_minor, vat_rate_basis_points)
			VALUES (?, ?, 1, 'Hosting', 1000, 6050, 0)`, s.tid, docID).Error
	}))
	in := s.row(t, "2026-11-20", 4210, "Example Buyer", "late transfer")

	got, err := svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{InvoiceID: inv})
	require.NoError(t, err)
	require.Len(t, got.Target.Waiting, 1)
	assert.Equal(t, typed, got.Target.Waiting[0].ID)
	before := len(s.outbox.Events)
	m, err := svc.Link(s.ctx, in, bankingapp.LinkInput{InvoiceID: inv, PaymentID: typed})
	require.NoError(t, err)
	require.Len(t, m.Payments, 1)
	assert.Equal(t, typed, m.Payments[0].PaymentID)
	only(t, s.outbox.Events[before:], events.InvoicePaymentBooked.Subject)
	var payments int64
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT COUNT(*) FROM invoice_payments WHERE invoice_id = ?`, inv).Scan(&payments).Error
	}))
	assert.Equal(t, int64(1), payments, "one payment, not two")

	out := s.row(t, "2026-11-06", -6050, "Example Cloud", "INV-55821")
	s.row(t, "2026-11-06", 6050, "Example Cloud", "INV-55821")
	got, err = svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{IncomingID: docID})
	require.NoError(t, err)
	assert.False(t, got.Target.MoneyIn)
	require.NotEmpty(t, got.Suggestions)
	assert.Equal(t, out, got.Suggestions[0].ID)
	assert.True(t, got.Suggestions[0].Best)
	assert.Equal(t, []string{out}, resultIDs(got.Results), "money out only")
	_, err = svc.Link(s.ctx, out, bankingapp.LinkInput{IncomingID: docID})
	require.NoError(t, err)
}

// A transaction dated in a closed year is matched all the same (#303):
// the search tells, for it, the first open day its match is booked on.
func TestPaymentSearch_Integration_LockedPeriodTellsWhereTheMatchIsBooked(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	svc := s.searching()
	inv := s.invoice(t, "2026-0060", "2026-11-02", 4210)
	row := s.row(t, "2026-11-05", 4210, "Example Buyer", "thanks")
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO financial_years (tenant_id, start_date, end_date, closed_at) VALUES (?, '2026-01-01', '2026-11-30', NOW())`, s.tid).Error
	}))

	got, err := svc.SearchPayments(s.ctx, bankingapp.PaymentSearchInput{InvoiceID: inv})
	require.NoError(t, err)
	require.NotEmpty(t, got.Results)
	require.NotNil(t, got.Results[0].BookedOn)
	assert.Equal(t, "2026-12-01", got.Results[0].BookedOn.Format(time.DateOnly))

	m, err := svc.Link(s.ctx, row, bankingapp.LinkInput{InvoiceID: inv})

	require.NoError(t, err)
	assert.Equal(t, banking.Matched, m.Transaction.State())
	require.NotNil(t, m.BookedOn)
	assert.Equal(t, "2026-12-01", m.BookedOn.Format(time.DateOnly))
}

// A shop with many transactions on several accounts: the search and its
// suggestions read them through indexes, as the app's role, under the
// policies.
func TestPaymentSearch_Integration_Volume(t *testing.T) {
	t.Parallel()
	gdb, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	tid, base := newTestTenant()
	ctx := tenant.WithRole(base, tenant.RoleCustomerOwner)
	n := volume(200_000, 3_000)
	seedBankVolume(t, gdb, tid, n)
	otherID, _ := newTestTenant()
	seedBankVolume(t, gdb, otherID, volume(20_000, 300))
	repo := repositories.NewBankingRepo(app)

	lo, hi := int64(4000), int64(4500)
	for _, tc := range []struct {
		name string
		run  func(ctx context.Context) error
	}{
		{"leads", func(ctx context.Context) error {
			list, err := repo.PaymentLeads(ctx, banking.LeadFilter{Currency: "EUR", MoneyIn: true, AmountMinor: 4210,
				IBAN: "NL91ABNA0417164300", Mentions: []string{"20260042", "RF1820260042"}, Limit: 200})
			if err == nil {
				assert.NotEmpty(t, list)
			}
			return err
		}},
		{"page", func(ctx context.Context) error {
			list, total, err := repo.FindTransactions(ctx, banking.PaymentFilter{Currency: "EUR", MoneyIn: true, Page: 3, PerPage: 20})
			if err == nil {
				assert.Len(t, list, 20)
				assert.Greater(t, total, 60)
			}
			return err
		}},
		{"text", func(ctx context.Context) error {
			list, _, err := repo.FindTransactions(ctx, banking.PaymentFilter{Currency: "EUR", MoneyIn: true, Text: "invoice 2026-0042", PerPage: 20})
			if err == nil {
				assert.NotEmpty(t, list)
			}
			return err
		}},
		{"amount", func(ctx context.Context) error {
			_, _, err := repo.FindTransactions(ctx, banking.PaymentFilter{Currency: "EUR", MoneyIn: false, AmountMin: &lo, AmountMax: &hi, PerPage: 20})
			return err
		}},
	} {
		require.NoError(t, tenant.WithTenant(ctx, app, tc.run)) // warm
		start := time.Now()
		require.NoError(t, tenant.WithTenant(ctx, app, tc.run))
		assertNotSlow(t, time.Since(start), 150*time.Millisecond, tc.name)
		if atVolume {
			explainAnalyze(t, ctx, app, tc.name, tc.run)
		}
		assertNoSeqScan(t, queryPlans(t, ctx, app, tc.run), "bank_transactions")
	}

	// The text search function's own condition reads the trigram index.
	plan := explainNoSeqScan(t, gdb, `SELECT id FROM bank_transactions
		WHERE public.bank_transaction_text(counterparty_name, counterparty_iban, description, bank_reference) LIKE '%20260042%'`)
	assert.Contains(t, plan, "bank_transactions_text_trgm_idx")
}

// seedBankVolume puts n transactions of a shop on three EUR accounts,
// straight into the table, over ten years: in and out, a few of them
// naming invoice 2026-0042 or coming from one IBAN.
func seedBankVolume(t *testing.T, db *gorm.DB, tid string, n int) {
	t.Helper()
	require.NoError(t, db.Exec(`INSERT INTO financial_accounts (tenant_id, name, kind, currency)
		SELECT ?, 'Account ' || g, 'bank', 'EUR' FROM generate_series(1, 3) g`, tid).Error)
	require.NoError(t, db.Exec(`INSERT INTO bank_transactions (tenant_id, account_id, booking_date, amount_minor, counterparty_name,
			counterparty_iban, description, source)
		SELECT ?, (SELECT id FROM financial_accounts WHERE tenant_id = ? ORDER BY id OFFSET g % 3 LIMIT 1),
			DATE '2016-01-01' + (g % 3650), (CASE WHEN g % 2 = 0 THEN 1 ELSE -1 END) * (100 + g % 9000),
			'Party ' || (g % 500), CASE WHEN g % 997 = 0 THEN 'NL91ABNA0417164300' ELSE '' END,
			CASE WHEN g % 1009 = 0 THEN 'invoice 2026-0042' ELSE 'payment ' || g END, 'manual'
		FROM generate_series(1, ?) g`, tid, tid, n).Error)
	require.NoError(t, db.Exec(`ANALYZE bank_transactions`).Error)
}

// The text search reads past the policies, so only the app's role may
// run it, as with product search's functions.
func TestPaymentSearch_Integration_onlyTheAppRunsTheTextSearch(t *testing.T) {
	t.Parallel()
	db, _ := newIntegrationDBAndDSN(t)
	for _, fn := range []string{
		"public.bank_transaction_text_ids(text[])",
		"public.bank_transaction_text(text, text, text, text)",
	} {
		var public, app bool
		require.NoError(t, db.Raw(`SELECT has_function_privilege('public', ?, 'EXECUTE'),
			has_function_privilege('commerceos_app', ?, 'EXECUTE')`, fn, fn).Row().Scan(&public, &app))
		assert.False(t, public, fn)
		assert.True(t, app, fn)
	}
}

// A pattern of fewer than three letters or digits has no trigram: the
// function skips it rather than read every transaction.
func TestPaymentSearch_Integration_shortPatternsFindNothing(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	id := s.row(t, "2026-03-02", 1000, "AB Shop", "Order XY")
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var ids []string
		require.NoError(t, tx(ctx).Raw(`SELECT public.bank_transaction_text_ids(ARRAY['AB', 'XY'])`).Scan(&ids).Error)
		assert.Empty(t, ids)
		require.NoError(t, tx(ctx).Raw(`SELECT public.bank_transaction_text_ids(ARRAY['ABS'])`).Scan(&ids).Error)
		assert.Equal(t, []string{id}, ids)
		return nil
	}))
}
