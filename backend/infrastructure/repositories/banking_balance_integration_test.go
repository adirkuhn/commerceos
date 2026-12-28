//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// An account booked on a ledger account holds what the books say from
// the day they start (the opening balance entry included); its statement
// is shown beside it. Without a ledger account the transactions and
// transfers since the account (and the books) started make the balance.
func TestBankingRepo_BalanceIsTheLedgerBalance(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		ledger := func(code, name, typ string) (id string) {
			raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, ?, ?, ?) RETURNING id`, &id, tid, code, name, typ)
			return id
		}
		bankLA, stripeLA := ledger("1100", "Bank", "liquid_assets"), ledger("1101", "Stripe", "liquid_assets")
		debtors, equity := ledger("1300", "Debtors", "current_assets"), ledger("0500", "Equity", "equity")
		// entry posts one balanced entry: amount on debit, less on credit.
		entry := func(kind, date, debit, credit string, amount int64) (id string) {
			raw(`INSERT INTO journal_entries (tenant_id, kind, entry_date) VALUES (?, ?, ?) RETURNING id`, &id, tid, kind, date)
			exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor) VALUES (?, ?, 0, ?, ?), (?, ?, 1, ?, ?)`,
				tid, id, debit, amount, tid, id, credit, -amount)
			return id
		}
		opened := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		main := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true,
			OpeningBalanceMinor: 100000, OpeningDate: &opened})
		stripe := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Stripe", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderStripe, Currency: "EUR", Active: true})
		till := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true,
			OpeningBalanceMinor: 5000, OpeningDate: &opened})
		exec(`UPDATE financial_accounts SET ledger_account_id = ? WHERE id = ?`, bankLA, main.ID)
		exec(`UPDATE financial_accounts SET ledger_account_id = ? WHERE id = ?`, stripeLA, stripe.ID)

		txn := func(account, date string, amount int64) *banking.Transaction {
			d, err := time.Parse(time.DateOnly, date)
			require.NoError(t, err)
			x := &banking.Transaction{TenantID: tid, AccountID: account, BookingDate: d, AmountMinor: amount, Source: banking.SourceManual}
			require.NoError(t, repo.CreateTransaction(ctx, x))
			return x
		}
		transfer := func(x *banking.Transaction, to string) {
			require.NoError(t, repo.AddAllocation(ctx, &banking.Allocation{TenantID: tid, TransactionID: x.ID, AmountMinor: x.AmountMinor,
				CounterAccountID: &to, Via: banking.ViaManual}))
		}

		// Before the books start: a payment and a payout that no longer count.
		entry("manual", "2025-12-15", stripeLA, debtors, 5000)
		transfer(txn(main.ID, "2025-12-20", 4000), stripe.ID)
		// The opening balance entry, dated the day before the books start.
		entry("opening", "2025-12-31", bankLA, equity, 100000)

		// A customer paid by card: booked on the provider's ledger account.
		var invoiceID string
		raw(`INSERT INTO invoices (tenant_id, status, number, currency, language, bill_to_name, issue_date, due_date)
			VALUES (?, 'issued', '2026-0007', 'EUR', 'en', 'Example Buyer', '2026-02-01', '2026-02-15') RETURNING id`, &invoiceID, tid)
		exec(`INSERT INTO invoice_payments (tenant_id, invoice_id, paid_on, amount_minor, ledger_account_id) VALUES (?, ?, '2026-02-03', 12100, ?)`,
			tid, invoiceID, stripeLA)
		entry("manual", "2026-02-03", stripeLA, debtors, 12100)
		// Stripe pays out to the bank.
		transfer(txn(main.ID, "2026-02-10", 9700), stripe.ID)
		entry("manual", "2026-02-10", bankLA, stripeLA, 9700)
		// A bank cost not booked yet.
		txn(main.ID, "2026-02-11", -450)
		// Money taken from the bank to the till, and an older one.
		transfer(txn(main.ID, "2026-02-12", -2000), till.ID)
		transfer(txn(main.ID, "2025-12-28", -1000), till.ID)
		txn(till.ID, "2025-12-30", -100)
		txn(till.ID, "2026-01-05", 300)

		exec(`INSERT INTO bookkeeping_settings (tenant_id, books_from) VALUES (?, '2026-01-01')`, tid)

		s, err := repo.GetAccount(ctx, stripe.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(12100-9700), s.BalanceMinor, "the ledger balance from the books' start: payments in, payouts out")
		assert.Nil(t, s.StatementBalanceMinor, "no statement of its own")
		assert.Equal(t, 3, s.Transactions, "the payment booked on it and both payouts")

		s, err = repo.GetAccount(ctx, main.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(100000+9700), s.BalanceMinor, "the opening balance entry plus the booked payout")
		require.NotNil(t, s.StatementBalanceMinor)
		assert.Equal(t, int64(100000+9700-450-2000), *s.StatementBalanceMinor, "the opening balance and the statement since the opening date")
		assert.Equal(t, 5, s.Transactions)
		assert.Zero(t, s.MissingOpeningMinor, "the opening balance entry covers it (#327)")
		assert.Equal(t, int64(-450-2000), s.UnbookedMinor, "the bank cost and the money to the till")

		s, err = repo.GetAccount(ctx, till.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(5000+300+2000), s.BalanceMinor, "no ledger account: its own rows and transfers in, since it opened")
		assert.Nil(t, s.StatementBalanceMinor)
		assert.Equal(t, 4, s.Transactions)

		all, err := repo.ListAccounts(ctx)
		require.NoError(t, err)
		require.Len(t, all, 3)
		byID := map[string]banking.Summary{}
		for _, a := range all {
			byID[a.ID] = a
		}
		assert.Equal(t, int64(2400), byID[stripe.ID].BalanceMinor, "the list works the same out for every account at once")
		assert.Equal(t, int64(109700), byID[main.ID].BalanceMinor)
		assert.Equal(t, int64(7300), byID[till.ID].BalanceMinor)

		// Without a books start every entry counts.
		exec(`UPDATE bookkeeping_settings SET books_from = NULL WHERE tenant_id = ?`, tid)
		s, err = repo.GetAccount(ctx, stripe.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(5000+12100-9700), s.BalanceMinor)
		s, err = repo.GetAccount(ctx, till.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(5000+300+2000), s.BalanceMinor, "still from the till's opening date")
		return nil
	}))
}

// An account without a ledger account counts from the day its opening
// balance is dated (#74, #127): opened before the books start, the rows
// and transfers between the two still count, or the balance would start
// from the opening balance yet skip what moved after it. Without an
// opening date its opening balance is taken as the books' start.
func TestBankingRepo_BalanceWithoutLedgerCountsFromTheOpeningDate(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		opened := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
		cash := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Cash", Kind: banking.KindCash, Currency: "EUR", Active: true,
			OpeningBalanceMinor: 1000, OpeningDate: &opened})
		undated := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Drawer", Kind: banking.KindCash, Currency: "EUR", Active: true,
			OpeningBalanceMinor: 700})
		bank := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Bank", Kind: banking.KindBank, Currency: "EUR", Active: true})
		txn := func(account, date string, amount int64) *banking.Transaction {
			d, err := time.Parse(time.DateOnly, date)
			require.NoError(t, err)
			x := &banking.Transaction{TenantID: tid, AccountID: account, BookingDate: d, AmountMinor: amount, Source: banking.SourceManual}
			require.NoError(t, repo.CreateTransaction(ctx, x))
			return x
		}
		transfer := func(x *banking.Transaction, to string) {
			require.NoError(t, repo.AddAllocation(ctx, &banking.Allocation{TenantID: tid, TransactionID: x.ID, AmountMinor: x.AmountMinor,
				CounterAccountID: &to, Via: banking.ViaManual}))
		}
		txn(cash.ID, "2025-11-20", 9999) // before it opened: never counts
		txn(cash.ID, "2025-12-10", 200)  // between the opening date and the books start
		transfer(txn(bank.ID, "2025-12-15", -300), cash.ID)
		txn(cash.ID, "2026-01-10", 50)
		txn(undated.ID, "2025-12-10", 40) // before the books start: its opening balance is dated then
		txn(undated.ID, "2026-01-10", 5)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO bookkeeping_settings (tenant_id, books_from) VALUES (?, '2026-01-01')`, tid).Error)

		s, err := repo.GetAccount(ctx, cash.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(1000+200+300+50), s.BalanceMinor, "everything since the opening date")
		s, err = repo.GetAccount(ctx, undated.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(700+5), s.BalanceMinor, "no opening date: from the books' start")
		return nil
	}))
}

// #327: every transaction since the books start is booked, but no opening
// balance was entered: what the statement says more is the part from
// before the start, not anything left to book.
func TestBankingRepo_AMissingOpeningBalanceIsNotUnbooked(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		var bankLA, sales string
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1100', 'Bank', 'liquid_assets') RETURNING id`, &bankLA, tid)
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '8000', 'Sales', 'revenue') RETURNING id`, &sales, tid)
		main := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		exec(`UPDATE financial_accounts SET ledger_account_id = ? WHERE id = ?`, bankLA, main.ID)
		exec(`INSERT INTO bookkeeping_settings (tenant_id, books_from) VALUES (?, '2026-01-01')`, tid)
		txn := func(date string, amount int64) {
			d, err := time.Parse(time.DateOnly, date)
			require.NoError(t, err)
			require.NoError(t, repo.CreateTransaction(ctx, &banking.Transaction{TenantID: tid, AccountID: main.ID, BookingDate: d, AmountMinor: amount, Source: banking.SourceManual}))
		}
		book := func(date string, amount int64) {
			var id string
			raw(`INSERT INTO journal_entries (tenant_id, kind, entry_date) VALUES (?, 'manual', ?) RETURNING id`, &id, tid, date)
			exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor) VALUES (?, ?, 0, ?, ?), (?, ?, 1, ?, ?)`,
				tid, id, bankLA, amount, tid, id, sales, -amount)
		}
		txn("2025-11-03", 30000) // before the books start
		txn("2025-12-12", 20000)
		txn("2026-01-10", 1500) // since: booked
		book("2026-01-10", 1500)

		s, err := repo.GetAccount(ctx, main.ID)
		require.NoError(t, err)
		require.NotNil(t, s.StatementBalanceMinor)
		assert.Equal(t, int64(51500), *s.StatementBalanceMinor)
		assert.Equal(t, int64(1500), s.BalanceMinor)
		assert.Equal(t, int64(50000), s.MissingOpeningMinor, "the part from before the books start")
		assert.Zero(t, s.UnbookedMinor, "nothing since the start is left to book")

		// One since the start not booked yet: both parts.
		txn("2026-01-20", -700)
		s, err = repo.GetAccount(ctx, main.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(50000), s.MissingOpeningMinor)
		assert.Equal(t, int64(-700), s.UnbookedMinor)
		return nil
	}))
}
