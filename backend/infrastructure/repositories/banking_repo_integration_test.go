//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

func bankAccount(t *testing.T, ctx context.Context, repo *repositories.BankingRepo, tid string, in banking.AccountInput) *banking.Account {
	t.Helper()
	a, err := banking.NewAccount(tid, in, time.Now().UTC())
	require.NoError(t, err)
	require.NoError(t, repo.CreateAccount(ctx, a))
	return a
}

func TestBankingRepo_ImportSkipsWhatIsThereAndSumsTheBalance(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()
	var accountID string

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		a := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true, OpeningBalanceMinor: 10000})
		day := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
		entries := []bankfile.Entry{
			{Date: day, Amount: 2500, ContraName: "Example Client B.V.", Message: "Invoice 2026-0001"},
			{Date: day, Amount: -450, Message: "coffee"},
			{Date: day, Amount: -450, Message: "coffee"},
		}
		now := time.Now().UTC()
		imp := &banking.Import{TenantID: tid, AccountID: a.ID, Format: "camt", FileName: "statement.xml", CreatedAt: now}
		added, err := repo.AddImported(ctx, imp, banking.FromEntries(*a, entries, now), nil)
		require.NoError(t, err)
		assert.Len(t, added, 3)
		assert.NotEmpty(t, added[0].ID)

		again := &banking.Import{TenantID: tid, AccountID: a.ID, Format: "camt", CreatedAt: now}
		more := append(entries, bankfile.Entry{Date: day, Amount: 100, TransactionID: "REF-9"})
		added, err = repo.AddImported(ctx, again, banking.FromEntries(*a, more, now), nil)
		require.NoError(t, err)
		require.Len(t, added, 1, "only the new row comes back")
		assert.Equal(t, int64(100), added[0].AmountMinor)
		assert.Equal(t, 3, again.Skipped)

		s, err := repo.GetAccount(ctx, a.ID)
		require.NoError(t, err)
		assert.Equal(t, a.ID, s.Account.ID, "the account itself is read, not only its sums")
		assert.Equal(t, a.Name, s.Account.Name)
		assert.Equal(t, a.Kind, s.Account.Kind)
		all, err := repo.ListAccounts(ctx)
		require.NoError(t, err)
		require.Len(t, all, 1)
		assert.Equal(t, a.ID, all[0].Account.ID)
		assert.Equal(t, a.IBAN, all[0].Account.IBAN)
		assert.Equal(t, int64(10000+2500-900+100), s.BalanceMinor)
		assert.Equal(t, 4, s.Transactions)
		assert.NotNil(t, s.LastImportAt)

		list, total, err := repo.ListTransactions(ctx, banking.Filter{AccountID: a.ID, Direction: "out"})
		require.NoError(t, err)
		assert.Equal(t, 2, total)
		assert.Len(t, list, 2)
		_, total, err = repo.ListTransactions(ctx, banking.Filter{Text: "example client"})
		require.NoError(t, err)
		assert.Equal(t, 1, total)

		imports, err := repo.ListImports(ctx, a.ID, 10)
		require.NoError(t, err)
		assert.Len(t, imports, 2)

		got, err := repo.GetImport(ctx, again.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, got.Added)
		require.NoError(t, repo.DeleteImport(ctx, again.ID))
		_, total, err = repo.ListTransactions(ctx, banking.Filter{AccountID: a.ID})
		require.NoError(t, err)
		assert.Equal(t, 3, total, "only the undone import's row went")
		var cost string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '4100', 'Office', 'expenses') RETURNING id`, tid).Scan(&cost).Error)
		first, _, err := repo.ListTransactions(ctx, banking.Filter{AccountID: a.ID, Direction: "out"})
		require.NoError(t, err)
		require.NoError(t, repo.AddAllocation(ctx, &banking.Allocation{TenantID: tid, TransactionID: first[0].ID, AmountMinor: -450, LedgerAccountID: &cost, Via: banking.ViaManual}))
		assert.ErrorIs(t, repo.DeleteImport(ctx, imp.ID), banking.ErrImportInUse)

		accountID = a.ID
		return nil
	}))
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error { return repo.DeleteAccount(ctx, accountID) })
	assert.ErrorIs(t, err, banking.ErrHasTransactions)
}

func TestBankingRepo_IBANIsOneAccountAndManualRowsChange(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()

	in := banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true}
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		bankAccount(t, ctx, repo, tid, in)
		return nil
	}))
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		dup, err := banking.NewAccount(tid, in, time.Now())
		require.NoError(t, err)
		return repo.CreateAccount(ctx, dup)
	})
	assert.ErrorIs(t, err, banking.ErrIBANTaken)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		found, err := repo.AccountByIBAN(ctx, "NL91ABNA0417164300")
		require.NoError(t, err)
		require.NotNil(t, found)
		none, err := repo.AccountByIBAN(ctx, "NL20INGB0001234567")
		require.NoError(t, err)
		assert.Nil(t, none)

		till := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Till", Kind: banking.KindCash, Currency: "EUR", Active: true})
		now := time.Now().UTC()
		tx, err := banking.NewManual(*till, banking.TransactionInput{BookingDate: now, AmountMinor: -300, Description: "milk"}, now)
		require.NoError(t, err)
		require.NoError(t, repo.CreateTransaction(ctx, tx))
		require.NoError(t, tx.Revise(banking.TransactionInput{BookingDate: now, AmountMinor: -350, Description: "milk and sugar"}, now))
		require.NoError(t, repo.UpdateTransaction(ctx, tx))
		got, err := repo.GetTransaction(ctx, tx.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(-350), got.AmountMinor)
		require.NoError(t, repo.DeleteTransaction(ctx, tx.ID))
		require.NoError(t, repo.DeleteAccount(ctx, till.ID))
		return nil
	}))
}

func TestBankingRepo_LinkLedgerWaitsForTheChart(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		first := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		require.NoError(t, repo.LinkLedger(ctx, first))
		assert.Nil(t, first.LedgerAccountID, "no chart yet")

		db, ok := txctx.FromContext(ctx)
		require.True(t, ok)
		require.NoError(t, db.Exec(`INSERT INTO chart_setups (tenant_id, scheme) VALUES (?, '')`, tid).Error)
		var bankID string
		require.NoError(t, db.Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, role) VALUES (?, '1100', 'Bank', 'liquid_assets', 'bank') RETURNING id`, tid).Scan(&bankID).Error)

		require.NoError(t, repo.LinkLedger(ctx, first))
		require.NotNil(t, first.LedgerAccountID)
		assert.Equal(t, bankID, *first.LedgerAccountID, "the first bank account is the chart's bank account")

		second := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Savings", Kind: banking.KindBank, Currency: "EUR", Active: true})
		require.NoError(t, repo.LinkLedger(ctx, second))
		require.NotNil(t, second.LedgerAccountID)
		var code, typ string
		require.NoError(t, db.Raw(`SELECT code FROM ledger_accounts WHERE id = ?`, *second.LedgerAccountID).Scan(&code).Error)
		require.NoError(t, db.Raw(`SELECT type FROM ledger_accounts WHERE id = ?`, *second.LedgerAccountID).Scan(&typ).Error)
		assert.Equal(t, "1101", code)
		assert.Equal(t, "liquid_assets", typ)

		require.NoError(t, repo.DeleteAccount(ctx, second.ID))
		var left int
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM ledger_accounts WHERE code = '1101'`).Scan(&left).Error)
		assert.Zero(t, left, "the ledger account made for it goes too")
		require.NoError(t, repo.DeleteAccount(ctx, first.ID))
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM ledger_accounts WHERE code = '1100'`).Scan(&left).Error)
		assert.Equal(t, 1, left, "the chart's own bank account stays")
		return nil
	}))
}

func TestBankingRepo_CSVMapping(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		a := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		got, err := repo.Mapping(ctx, a.ID)
		require.NoError(t, err)
		assert.Nil(t, got)

		one, three := 1, 3
		m := bankfile.CSVMapping{Delimiter: '\t', DecimalComma: true, DateFormat: "dd-mm-yyyy", SkipRows: 1, Date: 0, Amount: &three, Counterparty: &one}
		require.NoError(t, repo.SaveMapping(ctx, a.ID, m))
		m.SkipRows = 2
		require.NoError(t, repo.SaveMapping(ctx, a.ID, m))
		got, err = repo.Mapping(ctx, a.ID)
		require.NoError(t, err)
		assert.Equal(t, m, *got)
		return nil
	}))
}

func tx(ctx context.Context) *gorm.DB {
	db, _ := txctx.FromContext(ctx)
	return db
}

// HasBookings looks at the ledger account deleting the account would
// remove: the one made for it, not the chart's own bank account.
func TestBankingRepo_HasBookingsOnItsOwnLedgerAccount(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		book := func(debit, credit string) {
			var id string
			raw(`INSERT INTO journal_entries (tenant_id, kind, entry_date) VALUES (?, 'manual', '2026-12-01') RETURNING id`, &id, tid)
			exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor) VALUES (?, ?, 0, ?, 100), (?, ?, 1, ?, -100)`,
				tid, id, debit, tid, id, credit)
		}

		unlinked := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Unlinked", Kind: banking.KindBank, Currency: "EUR", Active: true})
		booked, err := repo.HasBookings(ctx, unlinked.ID)
		require.NoError(t, err)
		assert.False(t, booked, "no ledger account, no bookings")

		exec(`INSERT INTO chart_setups (tenant_id, scheme) VALUES (?, '')`, tid)
		var chartBank, equity string
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, role) VALUES (?, '1100', 'Bank', 'liquid_assets', 'bank') RETURNING id`, &chartBank, tid)
		raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '0500', 'Equity', 'equity') RETURNING id`, &equity, tid)
		require.NoError(t, repo.LinkLedger(ctx, unlinked))
		require.Equal(t, chartBank, *unlinked.LedgerAccountID)
		book(chartBank, equity)
		booked, err = repo.HasBookings(ctx, unlinked.ID)
		require.NoError(t, err)
		assert.False(t, booked, "the chart's own bank account stays when the account goes")

		savings := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Savings", Kind: banking.KindBank, Currency: "EUR", Active: true})
		require.NoError(t, repo.LinkLedger(ctx, savings))
		booked, err = repo.HasBookings(ctx, savings.ID)
		require.NoError(t, err)
		assert.False(t, booked)

		book(*savings.LedgerAccountID, equity)
		booked, err = repo.HasBookings(ctx, savings.ID)
		require.NoError(t, err)
		assert.True(t, booked)
		return nil
	}))
}
