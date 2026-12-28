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
	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestBankSources_ImportThenSyncAddsNoSecondRow: rows a bookkeeping import
// brought in (typed in, no key) are adopted by a file import and by a
// live reading of the same period; the next runs skip them by key, the
// balance counts each once, and another shop never sees the keys (read as
// the RLS-bound app role).
func TestBankSources_ImportThenSyncAddsNoSecondRow(t *testing.T) {
	t.Parallel()
	_, superDSN := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, superDSN)
	repo := repositories.NewBankingRepo(db)
	svc := bankingapp.NewService(db, repo, &eventrecordtest.Outbox{}).WithSources(repo)
	tid, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }

	var accountID string
	var old []string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		a := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
		accountID = a.ID
		for _, r := range []banking.Transaction{
			{BookingDate: day(10), AmountMinor: 12500, Description: "Payment from Acme Payments"},
			{BookingDate: day(11), AmountMinor: -4000, CounterpartyName: "Hosting Co", Description: "invoice 77"},
			{BookingDate: day(11), AmountMinor: 450, CounterpartyName: "Bakery"},
		} {
			r.TenantID, r.AccountID, r.Source = tid, a.ID, banking.SourceManual
			require.NoError(t, repo.CreateTransaction(ctx, &r))
			old = append(old, r.ID)
		}
		amount, name, desc := 1, 2, 3
		return repo.SaveMapping(ctx, a.ID, bankfile.CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", SkipRows: 1, Date: 0,
			Amount: &amount, Counterparty: &name, Description: &desc})
	}))

	// A statement file overlapping the import: one known row, one new.
	csv := []byte("Date,Amount,Name,Description\n2026-10-12,125.00,,ACME Payment from Acme Pay\n2026-10-13,9.99,Someone,new\n")
	imps, err := svc.Import(ctx, bankingapp.Upload{Name: "s.csv", Data: csv}, accountID)
	require.NoError(t, err)
	require.Len(t, imps, 1)
	assert.Equal(t, 1, imps[0].Added)
	assert.Equal(t, 1, imps[0].Adopted)
	again, err := svc.Import(ctx, bankingapp.Upload{Name: "s.csv", Data: csv}, accountID)
	require.NoError(t, err)
	assert.Equal(t, 0, again[0].Added)
	assert.Equal(t, 0, again[0].Adopted)
	assert.Equal(t, 2, again[0].Skipped, "the adopted row is known by the file's key now")

	// A live reading of the same period: the file's row and the typed-in
	// ones are adopted, two equal bank rows against one stored row keep
	// the second.
	feed := []bankfeed.Transaction{
		{ExternalID: "b1", BookingDate: day(11), AmountMinor: 12500, Description: "STRIPE Payment from Acme"},
		{ExternalID: "b2", BookingDate: day(11), AmountMinor: -4000, CounterpartyName: "HOSTING CO", Description: "inv 77"},
		{ExternalID: "b3", BookingDate: day(11), AmountMinor: 450, CounterpartyName: "Bakery"},
		{ExternalID: "b4", BookingDate: day(11), AmountMinor: 450, CounterpartyName: "Bakery"},
		{ExternalID: "b5", BookingDate: day(13), AmountMinor: 999, CounterpartyName: "Someone", Description: "new"},
	}
	sync := func() *banking.Import {
		imp := &banking.Import{TenantID: tid, AccountID: accountID, Format: "api", CreatedAt: time.Now().UTC()}
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			a, err := repo.GetAccount(ctx, accountID)
			require.NoError(t, err)
			ts, err := banking.FromFeed(a.Account, feed, imp.CreatedAt)
			require.NoError(t, err)
			keys := make([]string, len(ts))
			for i, t := range ts {
				keys[i] = t.DedupeKey
			}
			known, err := repo.KnownKeys(ctx, accountID, keys)
			require.NoError(t, err)
			var fresh []banking.Transaction
			for _, t := range ts {
				if !known[t.DedupeKey] {
					fresh = append(fresh, t)
				}
			}
			matches, err := bankingapp.TransactionFinder{Sources: repo}.FindExisting(ctx, fresh)
			require.NoError(t, err)
			at := map[int]string{}
			for _, m := range matches {
				at[m.Index] = m.ID
			}
			var add []banking.Transaction
			var adopt []banking.Adoption
			for i, t := range fresh {
				if id, ok := at[i]; ok {
					adopt = append(adopt, banking.Adoption{TransactionID: id, Incoming: t})
				} else {
					add = append(add, t)
				}
			}
			imp.Skipped = len(ts) - len(fresh)
			_, err = repo.AddImported(ctx, imp, add, adopt)
			return err
		}))
		return imp
	}
	first := sync()
	assert.Equal(t, 4, first.Adopted, "the typed-in rows and the file's row")
	assert.Equal(t, 1, first.Added, "the second equal bank row")
	second := sync()
	assert.Equal(t, 0, second.Added)
	assert.Equal(t, 5, second.Skipped)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s, err := repo.GetAccount(ctx, accountID)
		require.NoError(t, err)
		assert.Equal(t, 5, s.Transactions)
		assert.Equal(t, int64(12500-4000+450+450+999), s.BalanceMinor)
		got, err := repo.GetTransaction(ctx, old[0])
		require.NoError(t, err)
		assert.Equal(t, "b1", got.BankReference, "the stored row takes the bank's reference")
		assert.Equal(t, banking.SourceManual, got.Source, "and keeps its own source")
		span, err := repo.Span(ctx, accountID)
		require.NoError(t, err)
		assert.Equal(t, 5, span.Count)
		assert.Equal(t, day(10), *span.First)
		assert.Equal(t, day(13), *span.Last)
		return nil
	}))
	require.NoError(t, tenant.WithTenant(otherCtx, db, func(ctx context.Context) error {
		var n int64
		require.NoError(t, tx(ctx).Raw(`SELECT COUNT(*) FROM bank_transaction_sources`).Scan(&n).Error)
		assert.Zero(t, n, "another shop never sees the keys")
		return nil
	}))

	// Undoing the file import forgets its key, not the row it adopted.
	require.NoError(t, svc.UndoImport(ctx, again[0].ID))
	require.NoError(t, svc.UndoImport(ctx, imps[0].ID), "the adopted row is not the import's own")
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		_, err := repo.GetTransaction(ctx, old[0])
		return err
	}))
}

// TestBankSources_MergeMovesLinksAndKeepsTheJournalBalanced: a row stored
// twice, both posted; merging moves the payment, the allocation, the
// import link and the bank's key onto the row kept, the removed row's entry
// is reversed, and the journal stays balanced with the money counted once.
func TestBankSources_MergeMovesLinksAndKeepsTheJournalBalanced(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	day := time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)

	journalRepo := repositories.NewJournalRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	settingsRepo := repositories.NewTenantSettingsRepo(gdb)
	invRepo := repositories.NewInvoiceRepo(gdb)
	bankRepo := repositories.NewBankingRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	setups := repositories.NewLedgerSetupRepo(gdb)
	post := postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox), Entries: journalRepo,
		Index: repositories.NewPostingRepo(gdb), Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: invRepo,
		Documents: repositories.NewIncomingDocumentRepo(gdb), Bank: bankRepo, Matches: bankRepo, Outbox: outbox,
	})
	bank := bankingapp.NewService(gdb, bankRepo, outbox).WithSources(bankRepo)

	var keepID, dropID, bankLedger, mainID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		roles := map[ledger.Role]string{}
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		for _, a := range plan {
			roles[a.Role] = a.ID
		}
		bankLedger = roles[ledger.RoleBank]
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: time.Now().UTC()}))

		var vatID, customerID, accountID, tillID string
		raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, 'High', 'sales', 2100) RETURNING id`, &vatID, tid)
		raw(`INSERT INTO customers (tenant_id, email, first_name) VALUES (?, 'client@example.com', 'Client') RETURNING id`, &customerID, tid)
		raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency, ledger_account_id) VALUES (?, 'Main', 'bank', 'EUR', ?) RETURNING id`,
			&accountID, tid, roles[ledger.RoleBank])
		raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency, ledger_account_id) VALUES (?, 'Till', 'cash', 'EUR', ?) RETURNING id`,
			&tillID, tid, roles[ledger.RoleCash])
		inv := &invoices.Invoice{TenantID: tid, Status: invoices.Draft, Currency: "EUR", Language: "en", CustomerID: &customerID,
			BillTo: invoices.BillTo{Name: "Example Client"}, PaymentTermDays: 14,
			Lines: []invoices.Line{{Description: "Goods", QuantityMilli: 1000, UnitPriceMinor: 10000, VATCodeID: &vatID, VATRateBasisPoints: 2100}}}
		require.NoError(t, invRepo.Create(ctx, inv))
		require.NoError(t, inv.Issue("2026-0001", day))
		require.NoError(t, invRepo.Update(ctx, inv))

		// The bookkeeping import's row, matched, with its import link.
		keep := &banking.Transaction{TenantID: tid, AccountID: accountID, BookingDate: day, AmountMinor: 12100, CounterpartyName: "Example Client",
			Source: banking.SourceManual}
		require.NoError(t, bankRepo.CreateTransaction(ctx, keep))
		keepID, mainID = keep.ID, accountID
		pay := invoices.Payment{InvoiceID: inv.ID, PaidOn: day, AmountMinor: 12000, BankTransactionID: &keep.ID, BankLink: "manual"}
		require.NoError(t, invRepo.AddPayment(ctx, &pay))
		require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id)
			VALUES (?, 'adm', 'financial_mutation', 'm-1', ?)`, tid, keep.ID).Error)

		// The live connection's copy, carrying its own allocation.
		imp := &banking.Import{TenantID: tid, AccountID: accountID, Format: "api", CreatedAt: time.Now().UTC()}
		a, err := bankRepo.GetAccount(ctx, accountID)
		require.NoError(t, err)
		ts, err := banking.FromFeed(a.Account, []bankfeed.Transaction{{ExternalID: "bank-1", BookingDate: day.AddDate(0, 0, 1), AmountMinor: 12100,
			CounterpartyName: "EXAMPLE CLIENT"}}, imp.CreatedAt)
		require.NoError(t, err)
		added, err := bankRepo.AddImported(ctx, imp, ts, nil)
		require.NoError(t, err)
		require.Len(t, added, 1)
		dropID = added[0].ID
		return nil
	}))
	_, err := post.SyncAll(ctx, false)
	require.NoError(t, err)
	require.Equal(t, int64(24200), ledgerBalance(t, ctx, gdb, bankLedger), "both copies booked")

	pairs, err := bank.Duplicates(ctx, mainID)
	require.NoError(t, err)
	require.Len(t, pairs, 1)
	assert.Equal(t, keepID, pairs[0].Keep.ID, "the matched row is kept")
	assert.Equal(t, dropID, pairs[0].Drop.ID)

	kept, err := bank.Merge(ctx, keepID, dropID)
	require.NoError(t, err)
	assert.Equal(t, "bank-1", kept.BankReference)
	assert.Equal(t, int64(12000), kept.LinkedMinor, "the payment stays")

	require.NoError(t, post.Sync(ctx, posting.BankTransaction, dropID))
	require.NoError(t, post.Sync(ctx, posting.BankTransaction, keepID))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var target string
		require.NoError(t, tx(ctx).Raw(`SELECT target_id FROM moneybird_import_links WHERE source_id = 'm-1'`).Scan(&target).Error)
		assert.Equal(t, keepID, target, "the import link follows the row kept")
		var keyed string
		require.NoError(t, tx(ctx).Raw(`SELECT transaction_id FROM bank_transaction_sources WHERE source = 'api'`).Scan(&keyed).Error)
		assert.Equal(t, keepID, keyed, "the bank's key moves onto the row kept")
		var unbalanced int64
		require.NoError(t, tx(ctx).Raw(`SELECT COUNT(*) FROM (SELECT entry_id FROM journal_lines GROUP BY entry_id
			HAVING SUM(amount_minor) <> 0) x`).Scan(&unbalanced).Error)
		assert.Zero(t, unbalanced, "every entry balances")
		gone, err := journalRepo.LatestBySource(ctx, "bank_transaction", dropID)
		require.NoError(t, err)
		require.NotNil(t, gone)
		assert.NotEmpty(t, gone.ReversedByID, "the removed row's entry is reversed, not deleted")
		return nil
	}))
	assert.Equal(t, int64(12100), ledgerBalance(t, ctx, gdb, bankLedger), "the money is counted once")
}

func ledgerBalance(t *testing.T, ctx context.Context, db *gorm.DB, account string) int64 {
	t.Helper()
	var sum int64
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT COALESCE(SUM(amount_minor), 0) FROM journal_lines WHERE ledger_account_id = ?`, account).Scan(&sum).Error
	}))
	return sum
}

// TestBankSources_StartFromAndReportedBalance: a link keeps the day its
// reading starts, and the balance the bank reported is compared with the
// opening balance plus the transactions up to that day.
func TestBankSources_StartFromAndReportedBalance(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	accounts := repositories.NewBankingRepo(gdb)
	conns := repositories.NewBankConnectionRepo()
	tid, ctx := newTestTenant()
	now := time.Now().UTC()
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		a := bankAccount(t, ctx, accounts, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true, OpeningBalanceMinor: 1000})
		for _, r := range []banking.Transaction{{BookingDate: day(1), AmountMinor: 500}, {BookingDate: day(9), AmountMinor: 70}} {
			r.TenantID, r.AccountID, r.Source = tid, a.ID, banking.SourceManual
			require.NoError(t, accounts.CreateTransaction(ctx, &r))
		}
		none, err := accounts.ReportedBalance(ctx, a.ID)
		require.NoError(t, err)
		assert.Nil(t, none)

		c, err := banking.NewConsentConnection(tid, "NL", "Example Bank", "hash-2", now)
		require.NoError(t, err)
		require.NoError(t, conns.CreateConnection(ctx, c))
		start := day(10)
		require.NoError(t, conns.LinkAccount(ctx, c.ID, banking.LinkedAccount{AccountID: a.ID, ExternalID: "ext-1", StartFrom: &start}))
		got, err := conns.GetConnection(ctx, c.ID)
		require.NoError(t, err)
		require.Len(t, got.Accounts, 1)
		require.NotNil(t, got.Accounts[0].StartFrom)
		assert.Equal(t, start, *got.Accounts[0].StartFrom)

		require.NoError(t, accounts.SaveReportedBalance(ctx, a.ID, banking.ReportedBalance{AmountMinor: 1400, On: day(5)}))
		rep, err := accounts.ReportedBalance(ctx, a.ID)
		require.NoError(t, err)
		require.NotNil(t, rep)
		assert.Equal(t, banking.ReportedBalance{AmountMinor: 1400, On: day(5)}, *rep)
		own, err := accounts.StatementBalance(ctx, a.ID, rep.On)
		require.NoError(t, err)
		assert.Equal(t, int64(1500), own, "the row booked after the reported day does not count")

		// #328: a bank that gives no booked balance.
		require.NoError(t, accounts.SaveUnusableBalance(ctx, a.ID, []string{"ITAV", "XPCD"}))
		types, err := accounts.UnusableBalanceTypes(ctx, a.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"ITAV", "XPCD"}, types)
		rep, err = accounts.ReportedBalance(ctx, a.ID)
		require.NoError(t, err)
		assert.Nil(t, rep, "the old balance is not compared any more")
		require.NoError(t, accounts.SaveReportedBalance(ctx, a.ID, banking.ReportedBalance{AmountMinor: 1400, On: day(5)}))
		types, err = accounts.UnusableBalanceTypes(ctx, a.ID)
		require.NoError(t, err)
		assert.Empty(t, types)
		return nil
	}))
}

// A row typed in by hand and the same transaction a bookkeeping import
// brought later (both "manual") are offered as a pair; rows with nothing
// to compare but their amount and date are offered as a weak pair when
// nothing else could be the other half (#73, #127).
func TestBankSources_typedAndImportedRowsAndWeakPairs(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankingRepo(gdb)
	tid, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		acc := bankAccount(t, ctx, repo, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, Currency: "EUR", Active: true})
		row := func(src banking.Source, date string, amount int64, name, desc string) *banking.Transaction {
			d, err := time.Parse(time.DateOnly, date)
			require.NoError(t, err)
			x := &banking.Transaction{TenantID: tid, AccountID: acc.ID, BookingDate: d, AmountMinor: amount, Source: src,
				CounterpartyName: name, Description: desc}
			if src != banking.SourceManual {
				x.DedupeKey = "key-" + date
			}
			require.NoError(t, repo.CreateTransaction(ctx, x))
			return x
		}
		typed := row(banking.SourceManual, "2026-03-02", 2500, "Print shop", "flyers")
		imported := row(banking.SourceManual, "2026-03-03", 2500, "PRINT SHOP", "flyers march")
		require.NoError(t, tx(ctx).Exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id)
			VALUES (?, 'adm', 'financial_mutation', 'fm-1', ?)`, tid, imported.ID).Error)
		// Two typed rows alike are not offered: they can be genuine repeats.
		row(banking.SourceManual, "2026-03-10", 700, "Cafe", "lunch")
		row(banking.SourceManual, "2026-03-10", 700, "Cafe", "lunch")
		// A bank row with no text against a typed one-word row.
		bare := row(banking.SourceAPI, "2026-03-20", 1999, "", "")
		short := row(banking.SourceManual, "2026-03-21", 1999, "", "ok")

		rows, err := repo.SuspectRows(ctx, acc.ID)
		require.NoError(t, err)
		pairs := banking.SuspectedDuplicates(rows)
		require.Len(t, pairs, 2)
		byIDs := map[[2]string]string{}
		for _, p := range pairs {
			byIDs[[2]string{p.Keep.ID, p.Drop.ID}] = p.Reason
		}
		assert.Equal(t, banking.DuplicateAlikeText, byIDs[[2]string{typed.ID, imported.ID}], "the typed row was stored first")
		assert.Equal(t, banking.DuplicateAmountDate, byIDs[[2]string{bare.ID, short.ID}])
		return nil
	}))
}
