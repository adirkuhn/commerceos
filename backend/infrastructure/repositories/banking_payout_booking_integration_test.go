//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/ledger"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// payoutShop is a shop with a chart, a bank account and a Stripe account,
// both on their ledger accounts, and posting to read the books with.
type payoutShop struct {
	db                     *gorm.DB
	ctx                    context.Context
	tid                    string
	repo                   *repositories.BankingRepo
	svc                    *bankingapp.Service
	post                   *postingapp.Service
	outbox                 *eventrecordtest.Outbox
	bankID, stripeID       string
	bankLedger, stripeLA   string
	feesLedger, suspenseLA string
	warehouse              string
}

func newPayoutShop(t *testing.T) *payoutShop {
	t.Helper()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	s := &payoutShop{db: gdb, ctx: ctx, tid: tid, repo: repositories.NewBankingRepo(gdb), outbox: &eventrecordtest.Outbox{}}
	journalRepo, ledgerRepo := repositories.NewJournalRepo(gdb), repositories.NewLedgerRepo(gdb)
	settingsRepo, setups, invRepo := repositories.NewTenantSettingsRepo(gdb), repositories.NewLedgerSetupRepo(gdb), repositories.NewInvoiceRepo(gdb)
	s.post = postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), s.outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(gdb), Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: invRepo,
		Documents: repositories.NewIncomingDocumentRepo(gdb), Bank: s.repo, Matches: s.repo, Outbox: s.outbox,
	})
	s.svc = bankingapp.NewService(gdb, s.repo, s.outbox).WithSources(s.repo).
		WithMatching(s.repo, invRepo, invoicehandler.NewService(gdb, s.outbox), repositories.NewIncomingDocumentRepo(gdb),
			incominghandler.PaymentService(gdb, s.outbox)).
		WithPayouts(s.repo).WithPayoutBooking(s.repo, repositories.NewPeriodsRepo(gdb))
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		roles := map[ledger.Role]string{}
		for _, a := range plan {
			roles[a.Role] = a.ID
		}
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: time.Now().UTC()}))
		s.bankLedger, s.feesLedger, s.suspenseLA = roles[ledger.RoleBank], roles[ledger.RolePaymentFees], roles[ledger.RoleSuspense]
		require.NotEmpty(t, s.feesLedger)
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1105', 'Stripe', 'liquid_assets') RETURNING id`, &s.stripeLA, tid)
		raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency, ledger_account_id) VALUES (?, 'Main', 'bank', 'EUR', ?) RETURNING id`,
			&s.bankID, tid, s.bankLedger)
		raw(`INSERT INTO financial_accounts (tenant_id, name, kind, provider, currency, ledger_account_id)
			VALUES (?, 'Card payments', 'payment_provider', 'stripe', 'EUR', ?) RETURNING id`, &s.stripeID, tid, s.stripeLA)
		return nil
	}))
	_, s.warehouse = seedProductSKUWarehouse(t, gdb, ctx)
	return s
}

// paid books a customer's payment (or refund, negative) of an issued
// invoice on the Stripe ledger account, with the order's provider id.
func (s *payoutShop) paid(t *testing.T, number, on string, amount int64, ref string) string {
	t.Helper()
	var id string
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		var orderID *string
		if ref != "" {
			var id string
			raw(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, warehouse_id, currency_code, payment_external_id,
				occurred_at, created_at, updated_at) VALUES (?, 'pos', ?, ?, ?, 'EUR', ?, now(), now(), now()) RETURNING id`,
				&id, s.tid, "SO-"+number+ref, "SO-"+number+ref, s.warehouse, ref)
			orderID = &id
		}
		var invoiceID string
		raw(`SELECT id FROM invoices WHERE tenant_id = ? AND number = ?`, &invoiceID, s.tid, number)
		if invoiceID == "" {
			raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date, sales_order_id)
				VALUES (?, 'issued', ?, 'EUR', 'en', 'Example Buyer', ?, ?, ?) RETURNING id`, &invoiceID, s.tid, number, on, on, orderID)
		}
		raw(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor, ledger_account_id) VALUES (?, ?, ?, ?, ?) RETURNING id`,
			&id, s.tid, invoiceID, on, amount, s.stripeLA)
		return nil
	}))
	return id
}

// bankRow adds a bank statement row of the Main account.
func (s *payoutShop) bankRow(t *testing.T, on string, amount int64) string {
	t.Helper()
	d, err := time.Parse(time.DateOnly, on)
	require.NoError(t, err)
	r := &banking.Transaction{TenantID: s.tid, AccountID: s.bankID, BookingDate: d, AmountMinor: amount, Source: banking.SourceManual,
		CounterpartyName: "STRIPE", Description: "STRIPE PAYOUT"}
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error { return s.repo.CreateTransaction(ctx, r) }))
	return r.ID
}

func (s *payoutShop) balance(t *testing.T, ledgerID string) int64 {
	t.Helper()
	_, err := s.post.SyncAll(s.ctx, false)
	require.NoError(t, err)
	return ledgerBalance(t, s.ctx, s.db, ledgerID)
}

// Two payouts with payments, a refund and fees (made-up figures).
const bookedReport = "automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,net,reporting_category,description,payment_intent_id\n" +
	"po_B1,2026-11-04 00:00:00,txn_1,2026-11-01 10:00:00,eur,100.00,1.65,98.35,charge,Order 1,pi_1\n" +
	"po_B1,2026-11-04 00:00:00,txn_2,2026-11-02 10:00:00,eur,50.00,0.95,49.05,charge,Order 2,\n" +
	"po_B1,2026-11-04 00:00:00,txn_3,2026-11-03 10:00:00,eur,-20.00,0.00,-20.00,refund,Refund,pi_1\n" +
	"po_B2,2026-11-11 00:00:00,txn_4,2026-11-08 10:00:00,eur,80.00,1.37,78.63,charge,Order 3,pi_3\n"

// TestPayoutBooking_LinksPaymentsBooksFeesMatchesTheNet is the issue's
// main case: per payout its payments are linked, its fees booked on the
// payment fees account and its net matched to the bank row; the provider
// account's ledger moves by the fees and the payouts only, and a second
// reading adds nothing.
func TestPayoutBooking_LinksPaymentsBooksFeesMatchesTheNet(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	p1 := s.paid(t, "2026-0001", "2026-11-01", 10000, "pi_1")
	p2 := s.paid(t, "2026-0002", "2026-11-02", 5000, "")
	refund := s.paid(t, "2026-0001", "2026-11-03", -2000, "")
	p3 := s.paid(t, "2026-0003", "2026-11-08", 8000, "pi_3")
	row1 := s.bankRow(t, "2026-11-05", 12740)
	row2 := s.bankRow(t, "2026-11-12", 7863)
	before := s.balance(t, s.stripeLA)
	require.Equal(t, int64(10000+5000-2000+8000), before)

	got, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Name: "r.csv", Data: []byte(bookedReport)})
	require.NoError(t, err)
	require.NotNil(t, got.Booking)
	assert.Equal(t, 2, got.Booking.FeesBooked)
	assert.Equal(t, 2, got.Booking.RowsMatched)
	assert.Equal(t, 4, got.Booking.LinesLinked)
	assert.Zero(t, got.Booking.Unlinked)
	assert.Empty(t, got.Booking.Locked)

	fees := int64(165 + 95 + 137)
	assert.Equal(t, before-fees-12740-7863, s.balance(t, s.stripeLA), "the provider's ledger moves by the fees and the payouts, not the payments again")
	assert.Equal(t, fees, s.balance(t, s.feesLedger), "fees booked per payout")
	assert.Equal(t, int64(12740+7863), s.balance(t, s.bankLedger))
	assert.Zero(t, s.balance(t, s.suspenseLA), "nothing left waiting")

	list, _, err := s.svc.ListProviderPayouts(s.ctx, s.stripeID, 1, 10)
	require.NoError(t, err)
	require.Len(t, list, 2)
	b1 := list[1]
	assert.Equal(t, row1, *b1.BankTransactionID)
	require.NotNil(t, b1.FeeTransactionID)
	assert.Equal(t, row2, *list[0].BankTransactionID)
	one, err := s.svc.GetProviderPayout(s.ctx, b1.ID)
	require.NoError(t, err)
	linked := map[string]string{}
	for _, l := range one.Lines {
		require.NotNil(t, l.InvoicePaymentID, l.ExternalID)
		linked[l.ExternalID] = *l.InvoicePaymentID
	}
	assert.Equal(t, map[string]string{"txn_1": p1, "txn_2": p2, "txn_3": refund}, linked)
	two, err := s.svc.GetProviderPayout(s.ctx, list[0].ID)
	require.NoError(t, err)
	assert.Equal(t, p3, *two.Lines[0].InvoicePaymentID)

	again, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Data: []byte(bookedReport)})
	require.NoError(t, err)
	assert.Zero(t, again.Added)
	assert.Equal(t, PayoutBookingNone, *again.Booking, "a second reading books nothing")
	assert.Equal(t, before-fees-12740-7863, s.balance(t, s.stripeLA))
	var rows int64
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT COUNT(*) FROM bank_transactions WHERE account_id = ?`, s.stripeID).Scan(&rows).Error
	}))
	assert.Equal(t, int64(2), rows, "one fee row per payout, once")
}

var PayoutBookingNone = bankingapp.PayoutBooking{}

// TestPayoutBooking_AdoptsAPayoutMatchedByHand: the bank row was booked
// as a payout by hand (with a typed fee); the reading adopts both and
// books no second fee.
func TestPayoutBooking_AdoptsAPayoutMatchedByHand(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	s.paid(t, "2026-0003", "2026-11-08", 8000, "pi_3")
	row := s.bankRow(t, "2026-11-12", 7863)
	fee := int64(137)
	_, err := s.svc.BookPayout(s.ctx, row, bankingapp.PayoutInput{ProviderAccountID: s.stripeID, FeeMinor: &fee})
	require.NoError(t, err)
	before := s.balance(t, s.stripeLA)

	got, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Data: []byte(
		"automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,reporting_category\n" +
			"po_B2,2026-11-11 00:00:00,txn_4,2026-11-08 10:00:00,eur,80.00,1.37,charge\n")})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Booking.RowsAdopted)
	assert.Zero(t, got.Booking.RowsMatched)
	assert.Zero(t, got.Booking.FeesBooked, "the fee booked by hand is adopted")
	assert.Equal(t, before, s.balance(t, s.stripeLA), "nothing booked twice")
	p, err := s.svc.GetProviderPayout(s.ctx, got.Payouts[0].ID)
	require.NoError(t, err)
	assert.Equal(t, row, *p.BankTransactionID)
	require.NotNil(t, p.FeeTransactionID)
}

// TestPayoutBooking_LockedPeriodIsReportedNotBooked: a payout dated in a
// closed year is kept and reported, and nothing of it is booked.
func TestPayoutBooking_LockedPeriodIsReportedNotBooked(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	s.bankRow(t, "2026-11-05", 12740)
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO financial_years (tenant_id, start_date, end_date, closed_at) VALUES (?, '2026-01-01', '2026-11-30', NOW())`, s.tid).Error
	}))
	before := s.balance(t, s.stripeLA)

	got, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Data: []byte(bookedReport)})
	require.NoError(t, err)
	assert.Equal(t, 2, got.Added, "kept")
	assert.ElementsMatch(t, []string{"po_B1", "po_B2"}, got.Booking.Locked)
	assert.Zero(t, got.Booking.FeesBooked)
	assert.Zero(t, got.Booking.RowsMatched)
	assert.Equal(t, before, s.balance(t, s.stripeLA))
}

// TestPayoutBooking_BookPayoutOfALockedReportPayoutBooksNoSecondFee
// (#209): a report books payout P and its fee on 31 Dec, then Q4's VAT
// return is filed; P's bank row arrives on 2 Jan. "Book payout" links the
// row to P and moves the net on 2 Jan: the fee is not booked again and
// nothing is written in the locked period.
func TestPayoutBooking_BookPayoutOfALockedReportPayoutBooksNoSecondFee(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	s.paid(t, "2026-0003", "2026-12-30", 8000, "pi_3")
	got, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Data: []byte(
		"automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,reporting_category\n" +
			"po_B2,2026-12-31 00:00:00,txn_4,2026-12-30 10:00:00,eur,80.00,1.37,charge\n")})
	require.NoError(t, err)
	require.Equal(t, 1, got.Booking.FeesBooked)
	require.Zero(t, got.Booking.RowsMatched, "no bank row yet")
	stripeBefore, feesBefore := s.balance(t, s.stripeLA), s.balance(t, s.feesLedger)
	require.Equal(t, int64(137), feesBefore)
	lockedEntries := func() (n int64) {
		require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
			return tx(ctx).Raw(`SELECT COUNT(*) FROM journal_entries WHERE entry_date <= '2026-12-31'`).Scan(&n).Error
		}))
		return n
	}
	entries := lockedEntries()
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes)
			VALUES (?, '2026-10-01', '2026-12-31', 'quarter', NOW(), '{}')`, s.tid).Error
	}))
	row := s.bankRow(t, "2027-01-02", 7863)

	fee := int64(500)
	r, err := s.svc.BookPayout(s.ctx, row, bankingapp.PayoutInput{ProviderAccountID: s.stripeID, FeeMinor: &fee})
	require.NoError(t, err)
	assert.Equal(t, banking.FeeReport, r.Split.Detail)
	assert.Equal(t, int64(137), r.Split.FeeMinor)

	problems, err := s.post.SyncAll(s.ctx, false)
	require.NoError(t, err)
	assert.Zero(t, problems, "everything posts: nothing dated in the locked period")
	assert.Equal(t, feesBefore, s.balance(t, s.feesLedger), "the report's fee, once")
	assert.Equal(t, stripeBefore-7863, s.balance(t, s.stripeLA), "the provider account pays out the net only")
	assert.Equal(t, entries, lockedEntries(), "no entry in the locked period")
	p, err := s.svc.GetProviderPayout(s.ctx, got.Payouts[0].ID)
	require.NoError(t, err)
	require.NotNil(t, p.BankTransactionID)
	assert.Equal(t, row, *p.BankTransactionID)
	var feeRows int64
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT COUNT(*) FROM bank_transactions WHERE account_id = ?`, s.stripeID).Scan(&feeRows).Error
	}))
	assert.Equal(t, int64(1), feeRows, "one fee row: the report's")
}

// TestPayoutBooking_ChargebackBecomesARowToMatch: a chargeback no payment
// books becomes a row on the provider account, left to match; its fee is
// in the payout's fees.
func TestPayoutBooking_ChargebackBecomesARowToMatch(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	got, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Data: []byte(
		"automatic_payout_id,automatic_payout_effective_at,balance_transaction_id,created,currency,gross,fee,reporting_category,description\n" +
			"po_D1,2026-11-11 00:00:00,txn_9,2026-11-09 10:00:00,eur,-30.00,15.00,dispute,Chargeback\n" +
			"po_D1,2026-11-11 00:00:00,txn_8,2026-11-08 10:00:00,eur,80.00,1.37,charge,Order\n")})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Booking.RowsAdded)
	assert.Equal(t, 1, got.Booking.Unlinked, "the payment is not booked on the provider: listed, not booked here")
	assert.Equal(t, 1, got.Booking.FeesBooked)
	txs, _, err := s.svc.ListTransactions(s.ctx, banking.Filter{AccountID: s.stripeID, Page: 1, PerPage: 10})
	require.NoError(t, err)
	var amounts []int64
	for _, x := range txs {
		amounts = append(amounts, x.AmountMinor)
	}
	assert.ElementsMatch(t, []int64{-3000, -1637}, amounts)
}

// TestPayoutBooking_StatementAfterTheReportMatchesThePayouts: the payout
// report is read first, the bank statement after. The statement's row
// of a payout's net is matched to it; a payout whose amount comes in
// twice is left alone; reading the statement again changes nothing.
func TestPayoutBooking_StatementAfterTheReportMatchesThePayouts(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	s.paid(t, "2026-0001", "2026-11-01", 10000, "pi_1")
	s.paid(t, "2026-0002", "2026-11-02", 5000, "")
	s.paid(t, "2026-0001", "2026-11-03", -2000, "")
	s.paid(t, "2026-0003", "2026-11-08", 8000, "pi_3")
	got, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Name: "r.csv", Data: []byte(bookedReport)})
	require.NoError(t, err)
	require.Zero(t, got.Booking.RowsMatched, "no bank rows yet")
	before := s.balance(t, s.stripeLA)

	amount, name, desc := 1, 2, 3
	require.NoError(t, s.svc.SaveMapping(s.ctx, s.bankID, bankfile.CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", SkipRows: 1,
		Date: 0, Amount: &amount, Counterparty: &name, Description: &desc}))
	statement := []byte("Date,Amount,Name,Description\n" +
		"2026-11-05,127.40,STRIPE,STRIPE PAYOUT\n" +
		"2026-11-12,78.63,STRIPE,STRIPE PAYOUT\n" +
		"2026-11-13,78.63,STRIPE,STRIPE PAYOUT\n")
	s.outbox.Events = nil
	_, err = s.svc.Import(s.ctx, bankingapp.Upload{Name: "s.csv", Data: statement}, s.bankID)
	require.NoError(t, err)

	list, _, err := s.svc.ListProviderPayouts(s.ctx, s.stripeID, 1, 10)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.NotNil(t, list[1].BankTransactionID, "po_B1 matched")
	assert.Nil(t, list[0].BankTransactionID, "po_B2: two rows of its amount, never guess")
	assert.Equal(t, before-12740, s.balance(t, s.stripeLA), "the net moved from the provider to the bank")
	assert.Equal(t, int64(12740+2*7863), s.balance(t, s.bankLedger), "every row is on the bank; the two unsure ones wait in suspense")
	assert.Equal(t, int64(-2*7863), s.balance(t, s.suspenseLA))
	booked := 0
	for _, e := range s.outbox.Events {
		if e.Subject == "bank.provider_payout.booked" {
			booked++
		}
	}
	assert.Equal(t, 1, booked)

	_, err = s.svc.Import(s.ctx, bankingapp.Upload{Name: "s.csv", Data: statement}, s.bankID)
	require.NoError(t, err)
	assert.Equal(t, before-12740, s.balance(t, s.stripeLA), "the same statement again changes nothing")
}

// TestPayoutBooking_UnmatchedPayouts reads the payouts without a bank row
// by their net and day only.
func TestPayoutBooking_UnmatchedPayouts(t *testing.T) {
	t.Parallel()
	s := newPayoutShop(t)
	row := s.bankRow(t, "2026-11-05", 12740)
	_, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Data: []byte(bookedReport)})
	require.NoError(t, err)
	var got []banking.ProviderPayout
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var err error
		got, err = s.repo.UnmatchedPayouts(ctx, []int64{12740, 7863, 1}, mustDay(t, "2026-11-01"), mustDay(t, "2026-11-30"))
		return err
	}))
	require.Len(t, got, 1, "po_B1 has its row %s", row)
	assert.Equal(t, "po_B2", got[0].ExternalID)
	assert.Len(t, got[0].Lines, 1, "with its lines")
	require.NoError(t, tenant.WithTenant(s.ctx, s.db, func(ctx context.Context) error {
		var err error
		got, err = s.repo.UnmatchedPayouts(ctx, []int64{7863}, mustDay(t, "2026-11-12"), mustDay(t, "2026-11-30"))
		return err
	}))
	assert.Empty(t, got, "paid out before the days asked")
}

func mustDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	require.NoError(t, err)
	return d
}

// TestPayoutBooking_SuperAdminSeesOnlyTheShopInContext: a super admin's
// transaction bypasses RLS, so the lookups by amount and date name the
// shop themselves and never find another shop's payouts or rows (#180).
func TestPayoutBooking_SuperAdminSeesOnlyTheShopInContext(t *testing.T) {
	t.Parallel()
	a, b := newPayoutShop(t), newPayoutShop(t)
	for _, s := range []*payoutShop{a, b} {
		_, err := s.svc.ImportPayouts(s.ctx, s.stripeID, bankingapp.Upload{Data: []byte(bookedReport)})
		require.NoError(t, err)
	}
	rowA, rowB := a.bankRow(t, "2026-11-05", 12740), b.bankRow(t, "2026-11-05", 12740)
	pay := b.paid(t, "2026-0001", "2026-11-01", 10000, "pi_9")

	admin := tenant.WithSuperAdmin(a.ctx)
	require.NoError(t, tenant.WithTenant(admin, a.db, func(ctx context.Context) error {
		payouts, err := a.repo.UnmatchedPayouts(ctx, []int64{12740, 7863}, mustDay(t, "2026-11-01"), mustDay(t, "2026-11-30"))
		require.NoError(t, err)
		require.Len(t, payouts, 2)
		for _, p := range payouts {
			assert.Equal(t, a.tid, p.TenantID, p.ExternalID)
		}

		rows, err := a.repo.PayoutRowCandidates(ctx, a.stripeID, []int64{12740}, mustDay(t, "2026-11-01"), mustDay(t, "2026-11-30"))
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, rowA, rows[0].ID)
		assert.NotEqual(t, rowB, rows[0].ID)

		pays, err := a.repo.PaymentCandidates(ctx, b.stripeLA, mustDay(t, "2026-11-01"), mustDay(t, "2026-11-30"))
		require.NoError(t, err)
		assert.Empty(t, pays, "another shop's payment %s", pay)

		assert.ErrorIs(t, a.repo.SetPayoutRows(ctx, payoutOf(t, b), &rowA, nil), banking.ErrProviderPayoutNotFound)
		return nil
	}))
}

// payoutOf is one of the shop's payouts.
func payoutOf(t *testing.T, s *payoutShop) string {
	t.Helper()
	list, _, err := s.svc.ListProviderPayouts(s.ctx, s.stripeID, 1, 1)
	require.NoError(t, err)
	require.NotEmpty(t, list)
	return list[0].ID
}
