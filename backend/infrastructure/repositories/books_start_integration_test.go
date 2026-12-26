//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	journalapp "github.com/adirkuhn/commerceos/application/journal"
	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func on(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func onRef(s string) *time.Time { t := on(s); return &t }

// startBooks is reviewBooks (an invoice of 2026-11-03) with an older
// invoice, payments and bank transactions on both sides of 2026.
type startBooks struct {
	*reviewBooks
	owner                               context.Context
	periods                             *periodsapp.Service
	old, oldPaid, newPaid, oldTx, newTx string
}

func newStartBooks(t *testing.T) *startBooks {
	b := &startBooks{reviewBooks: newReviewBooks(t, false)}
	b.owner = tenant.WithRole(b.ctx, tenant.RoleCustomerOwner)
	repo := repositories.NewPeriodsRepo(b.db)
	b.periods = periodsapp.NewService(periodsapp.Deps{DB: b.db, Store: repo, Books: repositories.NewBooksStartRepo(b.db), Poster: b.poster,
		Entries: b.journal, Chart: b.ledger, Outbox: b.outbox, Now: func() time.Time { return on("2026-12-11") }})
	b.in(t, func(ctx context.Context) {
		invRepo := repositories.NewInvoiceRepo(b.db)
		bank := repositories.NewBankingRepo(b.db)
		var customer, account string
		require.NoError(t, tx(ctx).Raw(`SELECT id FROM customers`).Scan(&customer).Error)
		inv := &invoices.Invoice{TenantID: b.tid, Status: invoices.Draft, Currency: "EUR", Language: "en", CustomerID: &customer,
			BillTo: invoices.BillTo{Name: "Jan Voorbeeld"}, PaymentTermDays: 14,
			Lines: []invoices.Line{{Description: "Feijoada", QuantityMilli: 1000, UnitPriceMinor: 20000, VATCodeID: &b.vatCode, VATRateBasisPoints: 900}}}
		require.NoError(t, invRepo.Create(ctx, inv))
		require.NoError(t, inv.Issue("2025-0001", on("2025-12-30")))
		require.NoError(t, invRepo.Update(ctx, inv))
		b.old = inv.ID
		pay := func(day string, amount int64, bankTx *string) string {
			p := invoices.Payment{InvoiceID: inv.ID, PaidOn: on(day), AmountMinor: amount, BankTransactionID: bankTx}
			if bankTx != nil {
				p.BankLink = "manual"
			}
			require.NoError(t, invRepo.AddPayment(ctx, &p))
			return p.ID
		}
		b.oldPaid, b.newPaid = pay("2025-12-31", 1000, nil), pay("2026-01-01", 2000, nil)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency, ledger_account_id)
			VALUES (?, 'Main', 'bank', 'EUR', ?) RETURNING id`, b.tid, b.roles[ledger.RoleBank]).Scan(&account).Error)
		for day, id := range map[string]*string{"2025-12-31": &b.oldTx, "2026-01-05": &b.newTx} {
			in := &banking.Transaction{TenantID: b.tid, AccountID: account, BookingDate: on(day), AmountMinor: 5000, CounterpartyName: "Jan",
				Source: banking.SourceManual}
			require.NoError(t, bank.CreateTransaction(ctx, in))
			*id = in.ID
		}
		pay("2026-01-05", 5000, &b.newTx)
	})
	return b
}

func (b *startBooks) syncAll(t *testing.T, changed bool) {
	t.Helper()
	n, err := b.svc.SyncAll(b.ctx, changed)
	require.NoError(t, err)
	require.Zero(t, n)
}

func (b *startBooks) entries(t *testing.T) []journal.Entry {
	t.Helper()
	var out []journal.Entry
	b.in(t, func(ctx context.Context) {
		var err error
		out, _, err = b.journal.List(ctx, journal.Filter{Page: 1, PerPage: 100})
		require.NoError(t, err)
	})
	return out
}

func (b *startBooks) sources(t *testing.T) []string {
	out := []string{}
	for _, e := range b.entries(t) {
		if e.Source != nil {
			out = append(out, e.Source.ID)
		}
	}
	return out
}

func (b *startBooks) count(t *testing.T, q string, args ...any) (n int64) {
	t.Helper()
	b.in(t, func(ctx context.Context) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(&n).Error) })
	return n
}

func TestBooksStart_Integration_olderDocumentsStayAsRecords(t *testing.T) {
	t.Parallel()
	b := newStartBooks(t)
	b.syncAll(t, false)
	require.ElementsMatch(t, []string{b.invoice, b.old, b.oldPaid, b.newPaid, b.oldTx, b.newTx}, b.sources(t))
	_, err := b.periods.Overview(b.owner)
	require.NoError(t, err)

	p, err := b.periods.PreviewBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	assert.Equal(t, periods.BooksStartState{Entries: 3}, p.State)
	assert.Len(t, b.entries(t), 6, "a preview removes nothing")

	ov, err := b.periods.SetBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	require.Len(t, ov.Years, 1)
	assert.Equal(t, on("2026-01-01"), ov.Years[0].Start)
	assert.Equal(t, on("2026-01-01"), ov.VAT[0].Start)
	kept := []string{b.invoice, b.newPaid, b.newTx}
	assert.ElementsMatch(t, kept, b.sources(t))
	assert.EqualValues(t, 2, b.count(t, `SELECT COUNT(*) FROM invoices`), "documents stay")
	assert.EqualValues(t, 3, b.count(t, `SELECT COUNT(*) FROM posting_checks`))

	// A payment after the start on an older invoice books on debtors, on
	// its customer.
	for _, e := range b.entries(t) {
		if e.Source != nil && (e.Source.ID == b.newPaid || e.Source.ID == b.newTx) {
			l := e.Lines[len(e.Lines)-1]
			assert.Equal(t, b.roles[ledger.RoleDebtors], l.AccountID)
			assert.NotNil(t, l.CustomerID)
		}
	}

	// Neither a catch-up nor an event on the old document books it again.
	b.syncAll(t, false)
	b.syncAll(t, true)
	require.NoError(t, b.svc.Sync(b.ctx, posting.SalesInvoice, b.old))
	require.NoError(t, b.svc.Sync(b.ctx, posting.BankTransaction, b.oldTx))
	assert.ElementsMatch(t, kept, b.sources(t))
	assert.Len(t, b.entries(t), 3, "and nothing is reversed")

	// Moving it back posts them again.
	_, err = b.periods.SetBooksStart(b.owner, nil)
	require.NoError(t, err)
	b.syncAll(t, false)
	assert.ElementsMatch(t, append(kept, b.old, b.oldPaid, b.oldTx), b.sources(t))
}

func TestBooksStart_Integration_entriesBookedLaterAndReversalsGoToo(t *testing.T) {
	t.Parallel()
	b := newStartBooks(t)
	b.syncAll(t, false)
	b.in(t, func(ctx context.Context) {
		// The old invoice's entry is reversed in 2026 and booked again
		// there, as a locked period makes it.
		e, err := b.journal.LatestBySource(ctx, "sales_invoice", b.old)
		require.NoError(t, err)
		_, err = b.poster.Reverse(ctx, e.ID, on("2026-02-01"))
		require.NoError(t, err)
		_, err = b.poster.Post(ctx, journal.Draft{Kind: journal.KindAuto, Date: on("2026-02-01"), DocumentDate: on("2025-12-30"),
			Source: &journal.Source{Type: "sales_invoice", ID: b.old, Version: 2}, Lines: e.Lines})
		require.NoError(t, err)
	})
	p, err := b.periods.PreviewBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	assert.Equal(t, 5, p.State.Entries)
	_, err = b.periods.SetBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	got := b.entries(t)
	assert.Len(t, got, 3)
	for _, e := range got {
		assert.Equal(t, journal.KindAuto, e.Kind)
		assert.NotEqual(t, b.old, e.Source.ID)
	}
}

func TestBooksStart_Integration_nothingIsPostedBeforeIt(t *testing.T) {
	t.Parallel()
	b := newStartBooks(t)
	_, err := b.periods.SetBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	svc := journalapp.NewService(b.db, b.poster, b.journal, b.journal, repositories.NewPeriodsRepo(b.db))
	lines := []journal.Line{{AccountID: b.roles[ledger.RoleBank], AmountMinor: 100}, {AccountID: b.roles[ledger.RoleSales], AmountMinor: -100}}
	_, err = svc.CreateManual(b.ctx, on("2025-12-31"), "", lines)
	assert.ErrorIs(t, err, periods.ErrBeforeBooks)
	_, err = svc.SetOpening(b.ctx, on("2025-12-31"), lines)
	assert.ErrorIs(t, err, periods.ErrBeforeBooks)
	var customer string
	b.in(t, func(ctx context.Context) {
		require.NoError(t, tx(ctx).Raw(`SELECT id FROM customers`).Scan(&customer).Error)
	})
	svc.WithNames(repositories.NewFinancialReportsRepo(b.db))
	owed := []journal.Line{{AccountID: b.roles[ledger.RoleDebtors], AmountMinor: 100, CustomerID: &customer},
		{AccountID: b.roles[ledger.RoleSales], AmountMinor: -100}}
	_, err = svc.SetOpening(b.ctx, on("2026-01-01"), owed)
	require.NoError(t, err)
	opening, err := svc.Opening(b.ctx)
	require.NoError(t, err)
	assert.Equal(t, on("2026-01-01"), opening.Date)
	assert.Equal(t, &customer, opening.Lines[0].CustomerID)
	assert.Equal(t, "Jan", opening.Lines[0].PartyName)

	// The database refuses it as well.
	err = tenant.WithTenant(b.ctx, b.db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO journal_entries (tenant_id, kind, entry_date) VALUES (?, 'manual', '2025-12-31')`, b.tid).Error
	})
	assert.ErrorContains(t, err, "BEFORE_BOOKS_START")

	// With an opening balance standing, going back would count twice.
	_, err = b.periods.SetBooksStart(b.owner, nil)
	assert.ErrorIs(t, err, periods.ErrBooksStartBlocked)
	assert.ErrorContains(t, err, "opening_balance")
}

func TestBooksStart_Integration_periodsFiledElsewhereGo(t *testing.T) {
	t.Parallel()
	b := newStartBooks(t)
	b.syncAll(t, false)
	b.in(t, func(ctx context.Context) {
		require.NoError(t, tx(ctx).Exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes, filed_elsewhere)
			VALUES (?, '2025-10-01', '2025-12-31', 'quarter', NOW(), '{}', TRUE)`, b.tid).Error)
	})
	err := tenant.WithTenant(b.ctx, b.db, func(ctx context.Context) error { return tx(ctx).Exec(`DELETE FROM vat_periods`).Error })
	assert.ErrorContains(t, err, "PERIOD_LOCKED", "only moving the start removes one")

	p, err := b.periods.PreviewBooksStart(b.owner, onRef("2025-12-01"))
	require.NoError(t, err)
	assert.Equal(t, []periods.BooksStartBlocker{periods.BooksVATSplit}, p.State.Blockers())
	ov, err := b.periods.SetBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	for _, v := range ov.VAT {
		assert.False(t, v.Filed())
		assert.False(t, v.Start.Before(on("2026-01-01")))
	}
}

func TestBooksStart_Integration_refused(t *testing.T) {
	t.Parallel()
	exec := func(q string) func(*testing.T, *startBooks) {
		return func(t *testing.T, b *startBooks) {
			b.in(t, func(ctx context.Context) { require.NoError(t, tx(ctx).Exec(q, b.tid).Error) })
		}
	}
	manual := func(kind journal.Kind, date string, reverseOn string) func(*testing.T, *startBooks) {
		return func(t *testing.T, b *startBooks) {
			b.in(t, func(ctx context.Context) {
				e, err := b.poster.Post(ctx, journal.Draft{Kind: kind, Date: on(date), Lines: []journal.Line{
					{AccountID: b.roles[ledger.RoleBank], AmountMinor: 100}, {AccountID: b.roles[ledger.RoleSales], AmountMinor: -100}}})
				require.NoError(t, err)
				if reverseOn != "" {
					_, err = b.poster.Reverse(ctx, e.ID, on(reverseOn))
					require.NoError(t, err)
				}
			})
		}
	}
	cases := map[string]struct {
		set  func(*testing.T, *startBooks)
		want periods.BooksStartBlocker
	}{
		"entry by hand":    {manual(journal.KindManual, "2025-06-01", ""), periods.BooksOwnEntries},
		"opening balance":  {manual(journal.KindOpening, "2025-01-01", ""), periods.BooksOwnEntries},
		"reversed by hand": {manual(journal.KindManual, "2025-06-01", "2025-12-31"), periods.BooksOwnEntries},
		"closed year":      {exec(`INSERT INTO financial_years (tenant_id, start_date, end_date, closed_at) VALUES (?, '2025-01-01', '2025-12-31', NOW())`), periods.BooksYearClosed},
		"VAT filed here":   {exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes) VALUES (?, '2025-10-01', '2025-12-31', 'quarter', NOW(), '{}')`), periods.BooksVATFiled},
		"OSS return filed": {exec(`INSERT INTO oss_returns (tenant_id, start_date, filed_at, lines) VALUES (?, '2025-10-01', NOW(), '[]')`), periods.BooksVATFiled},
		"filed return counts": {func(t *testing.T, b *startBooks) {
			b.in(t, func(ctx context.Context) {
				e, err := b.journal.LatestBySource(ctx, "sales_invoice", b.old)
				require.NoError(t, err)
				_, err = b.poster.Reverse(ctx, e.ID, on("2026-02-01"))
				require.NoError(t, err)
			})
			exec(`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes) VALUES (?, '2026-01-01', '2026-03-31', 'quarter', NOW(), '{}')`)(t, b)
		}, periods.BooksVATFiled},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			b := newStartBooks(t)
			b.syncAll(t, false)
			c.set(t, b)
			before := len(b.entries(t))
			p, err := b.periods.PreviewBooksStart(b.owner, onRef("2026-01-01"))
			require.NoError(t, err)
			assert.Equal(t, []periods.BooksStartBlocker{c.want}, p.State.Blockers())
			_, err = b.periods.SetBooksStart(b.owner, onRef("2026-01-01"))
			assert.ErrorIs(t, err, periods.ErrBooksStartBlocked)
			assert.Len(t, b.entries(t), before, "nothing removed")
		})
	}

	t.Run("moving back past a filed period", func(t *testing.T) {
		b := newStartBooks(t)
		_, err := b.periods.SetBooksStart(b.owner, onRef("2026-01-01"))
		require.NoError(t, err)
		exec(`UPDATE vat_periods SET filed_at = NOW(), filed_boxes = '{}' WHERE tenant_id = ? AND start_date = '2026-01-01'`)(t, b)
		_, err = b.periods.SetBooksStart(b.owner, onRef("2025-01-01"))
		assert.ErrorContains(t, err, "later_locked")
	})
}

// An asset bought before the start is in the opening balance: its
// purchase and earlier months are not posted, its months from the start
// on are. Stock kept in the books before the start counts from the start.
func TestBooksStart_Integration_assetsAndStock(t *testing.T) {
	t.Parallel()
	b := newStartBooks(t)
	var asset string
	b.in(t, func(ctx context.Context) {
		var accounts []string
		require.NoError(t, tx(ctx).Raw(`SELECT id FROM ledger_accounts ORDER BY code LIMIT 3`).Scan(&accounts).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO fixed_assets (tenant_id, name, asset_account_id, depreciation_account_id, expense_account_id,
				purchase_date, cost_minor, life_months, start_month)
			VALUES (?, 'Oven', ?, ?, ?, '2025-11-10', 120000, 12, '2025-11-01') RETURNING id`, b.tid, accounts[0], accounts[1], accounts[2]).Scan(&asset).Error)
		require.NoError(t, repositories.NewStockBooksRepo(b.db).SetFrom(ctx, onRef("2025-06-01")))
	})
	_, err := b.periods.SetBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	b.in(t, func(ctx context.Context) {
		assets := repositories.NewFixedAssetRepo(b.db)
		ids, err := assets.DueMonthIDs(ctx, b.tid, on("2026-03-31"))
		require.NoError(t, err)
		var months []string
		for _, id := range ids {
			_, m, ok, err := assets.Month(ctx, id)
			require.NoError(t, err)
			require.True(t, ok)
			months = append(months, m.Format("2006-01"))
		}
		require.NotEmpty(t, months)
		assert.Equal(t, "2026-01", months[0])

		var old string
		require.NoError(t, tx(ctx).Raw(`SELECT id FROM fixed_asset_months WHERE month = '2025-12-01'`).Scan(&old).Error)
		before, err := b.index.BeforeBooks(ctx, posting.AssetDepreciation, old)
		require.NoError(t, err)
		assert.True(t, before)

		from, err := repositories.NewStockBooksRepo(b.db).From(ctx)
		require.NoError(t, err)
		assert.Equal(t, onRef("2026-01-01"), from)
		for day, want := range map[string]bool{"20251231": true, "20260101": false} {
			got, err := b.index.BeforeBooks(ctx, posting.StockDay, day+"-0000-0000-0000-000000000000")
			require.NoError(t, err)
			assert.Equal(t, want, got, day)
		}
	})
}

// At volume, the preview and the removal stay fast.
func TestBooksStart_Integration_atVolume(t *testing.T) {
	t.Parallel()
	b := newStartBooks(t)
	b.in(t, func(ctx context.Context) {
		require.NoError(t, tx(ctx).Exec(`WITH e AS (
				INSERT INTO journal_entries (tenant_id, kind, entry_date, source_type, source_id, source_version)
				SELECT ?, 'auto', DATE '2023-01-01' + (g % 1400), 'sales_invoice', gen_random_uuid(), 1 FROM generate_series(1, ?) g
				RETURNING id)
			INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor)
			SELECT ?, e.id, p.pos, CASE p.pos WHEN 0 THEN ?::uuid ELSE ?::uuid END, CASE p.pos WHEN 0 THEN 100 ELSE -100 END
			FROM e CROSS JOIN (VALUES (0), (1)) AS p(pos)`, b.tid, volume(30000, 500), b.tid, b.roles[ledger.RoleDebtors], b.roles[ledger.RoleSales]).Error)
		for _, q := range []string{`ANALYZE journal_entries`, `ANALYZE journal_lines`} {
			require.NoError(t, tx(ctx).Exec(q).Error)
		}
		var plan []string
		require.NoError(t, tx(ctx).Raw(`EXPLAIN ANALYZE SELECT COALESCE('2025-01-01'::date < s.books_from, FALSE) FROM bookkeeping_settings s WHERE s.tenant_id = ?`, b.tid).Scan(&plan).Error)
		t.Log(strings.Join(plan, "\n"))
	})
	start := time.Now()
	p, err := b.periods.PreviewBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	assert.Greater(t, p.State.Entries, volume(20000, 300))
	t.Logf("preview of %d entries: %v", p.State.Entries, time.Since(start))
	assertNotSlow(t, time.Since(start), 2*time.Second)
	start = time.Now()
	_, err = b.periods.SetBooksStart(b.owner, onRef("2026-01-01"))
	require.NoError(t, err)
	t.Logf("removal: %v", time.Since(start))
	assertNotSlow(t, time.Since(start), 20*time.Second)
	assert.Zero(t, b.count(t, `SELECT COUNT(*) FROM journal_entries WHERE entry_date < '2026-01-01'`))
}

// A super admin starting a shop's books sees that shop only (#14, #127):
// another shop's closed year, filed VAT period, OSS return and own books
// start neither block it nor count, and nothing of the other shop is
// removed. Read through a connection that ignores the row security, so
// the queries' own tenant filters are what is tested.
func TestBooksStart_Integration_superAdminSeesOneShop(t *testing.T) {
	t.Parallel()
	b := newStartBooks(t)
	b.syncAll(t, false)
	other := idgen.NewV4()
	b.in(t, func(ctx context.Context) {
		for _, q := range []string{
			`INSERT INTO financial_years (tenant_id, start_date, end_date, closed_at) VALUES (?, '2025-01-01', '2025-12-31', NOW())`,
			`INSERT INTO financial_years (tenant_id, start_date, end_date) VALUES (?, '2024-01-01', '2024-12-31')`,
			`INSERT INTO vat_periods (tenant_id, start_date, end_date, frequency, filed_at, filed_boxes) VALUES (?, '2025-10-01', '2025-12-31', 'quarter', NOW(), '{}')`,
			`INSERT INTO oss_returns (tenant_id, start_date, filed_at, lines) VALUES (?, '2025-10-01', NOW(), '[]')`,
			`INSERT INTO bookkeeping_settings (tenant_id, books_from) VALUES (?, '2027-01-01')`,
		} {
			require.NoError(t, tx(ctx).Exec(q, other).Error)
		}
	})
	admin := tenant.WithSuperAdmin(tenant.WithRole(b.ctx, tenant.RoleSuperAdmin))

	books := repositories.NewBooksStartRepo(b.db)
	b.in(t, func(ctx context.Context) {
		ctx = tenant.WithSuperAdmin(ctx)
		st, err := books.State(ctx, nil, onRef("2026-01-01"))
		require.NoError(t, err)
		assert.Empty(t, st.Blockers(), "the other shop's closed year and filed returns are not this shop's")
		from, err := books.BooksFrom(ctx)
		require.NoError(t, err)
		assert.Nil(t, from, "the other shop's books start is not this shop's")
		lock, err := books.Lock(ctx)
		require.NoError(t, err)
		assert.Nil(t, lock.YearsTo)
		assert.Nil(t, lock.VATTo)
	})

	_, err := b.periods.SetBooksStart(admin, onRef("2026-01-01"))
	require.NoError(t, err)
	assert.EqualValues(t, 2, b.count(t, `SELECT COUNT(*) FROM financial_years WHERE tenant_id = ?`, other), "the other shop's years stay")
	assert.EqualValues(t, 1, b.count(t, `SELECT COUNT(*) FROM vat_periods WHERE tenant_id = ?`, other))
	var from time.Time
	b.in(t, func(ctx context.Context) {
		require.NoError(t, tx(ctx).Raw(`SELECT books_from FROM bookkeeping_settings WHERE tenant_id = ?`, other).Scan(&from).Error)
	})
	assert.Equal(t, "2027-01-01", from.Format(time.DateOnly))
}
