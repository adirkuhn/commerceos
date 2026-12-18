//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type journalChart struct{ bank, sales, vat, rent string }

func seedJournalChart(t *testing.T, gdb *gorm.DB, ctx context.Context, tid string) journalChart {
	t.Helper()
	var c journalChart
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		add := func(code, name, typ string, pos int) string {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position) VALUES (?, ?, ?, ?, ?) RETURNING id`,
				tid, code, name, typ, pos).Scan(&id).Error)
			return id
		}
		c = journalChart{bank: add("1100", "Bank", "liquid_assets", 1), sales: add("8000", "Sales", "revenue", 3),
			vat: add("1600", "VAT to pay", "current_liabilities", 2), rent: add("4000", "Rent", "expenses", 4)}
		return nil
	}))
	return c
}

func jday(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func entry(tid string, kind journal.Kind, date time.Time, lines ...journal.Line) *journal.Entry {
	for i := range lines {
		lines[i].Position = i
	}
	return &journal.Entry{TenantID: tid, Kind: kind, Date: date, CreatedAt: time.Now().UTC(), Lines: lines}
}

func TestJournal_PostReadAndReverse(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)

	var saleID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		sale := entry(tid, journal.KindManual, jday(3, 2),
			journal.Line{AccountID: c.bank, AmountMinor: 12100, Description: "till"},
			journal.Line{AccountID: c.sales, AmountMinor: -10000},
			journal.Line{AccountID: c.vat, AmountMinor: -2100})
		sale.Description = "Cash sale"
		require.NoError(t, repo.Insert(ctx, sale))
		saleID = sale.ID
		require.NotEmpty(t, sale.Lines[2].ID)

		// A second entry in the same transaction: the balance check is
		// deferred again after the first.
		rent := entry(tid, journal.KindManual, jday(3, 5),
			journal.Line{AccountID: c.rent, AmountMinor: 50000}, journal.Line{AccountID: c.bank, AmountMinor: -50000})
		require.NoError(t, repo.Insert(ctx, rent))
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		got, err := repo.Get(ctx, saleID)
		require.NoError(t, err)
		assert.Equal(t, "Cash sale", got.Description)
		assert.Equal(t, jday(3, 2), got.Date)
		require.Len(t, got.Lines, 3)
		assert.Equal(t, "till", got.Lines[0].Description)
		assert.Equal(t, int64(-2100), got.Lines[2].AmountMinor)
		assert.Empty(t, got.ReversedByID)

		r, err := got.Reverse(jday(3, 31), time.Now().UTC())
		require.NoError(t, err)
		require.NoError(t, repo.Insert(ctx, r))
		got, err = repo.Get(ctx, saleID)
		require.NoError(t, err)
		assert.Equal(t, r.ID, got.ReversedByID)

		_, err = repo.Get(ctx, "not-a-uuid")
		assert.ErrorIs(t, err, journal.ErrNotFound)
		_, err = repo.Get(ctx, "00000000-0000-0000-0000-000000000000")
		assert.ErrorIs(t, err, journal.ErrNotFound)
		return nil
	}))

	// Reversing twice is refused by the database too.
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		again := entry(tid, journal.KindReversal, jday(4, 1),
			journal.Line{AccountID: c.bank, AmountMinor: -12100}, journal.Line{AccountID: c.sales, AmountMinor: 10000}, journal.Line{AccountID: c.vat, AmountMinor: 2100})
		again.ReversesID = saleID
		return repo.Insert(ctx, again)
	})
	assert.ErrorIs(t, err, journal.ErrAlreadyReversed)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		list, total, err := repo.List(ctx, journal.Filter{})
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		require.Len(t, list, 3)
		assert.Equal(t, journal.KindReversal, list[0].Kind, "newest first")

		_, total, err = repo.List(ctx, journal.Filter{AccountID: c.rent})
		require.NoError(t, err)
		assert.Equal(t, 1, total)
		_, total, err = repo.List(ctx, journal.Filter{Text: "TILL"})
		require.NoError(t, err)
		assert.Equal(t, 2, total, "the sale and its reversal carry the line text")
		_, total, err = repo.List(ctx, journal.Filter{Kind: journal.KindManual, From: ptrTime(jday(3, 3))})
		require.NoError(t, err)
		assert.Equal(t, 1, total)
		page, total, err := repo.List(ctx, journal.Filter{Page: 2, PerPage: 2})
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		assert.Len(t, page, 1)
		return nil
	}))
}

func TestJournal_DatabaseKeepsTheBooksBalancedAndAppendOnly(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)

	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return repo.Insert(ctx, entry(tid, journal.KindManual, jday(1, 1),
			journal.Line{AccountID: c.bank, AmountMinor: 100}, journal.Line{AccountID: c.sales, AmountMinor: -99}))
	})
	assert.ErrorIs(t, err, journal.ErrUnbalanced)

	err = tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return repo.Insert(ctx, entry(tid, journal.KindManual, jday(1, 1)))
	})
	assert.ErrorIs(t, err, journal.ErrUnbalanced, "an entry without lines")

	// Lines written straight to the table are checked at commit.
	err = tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var id string
		require.NoError(t, tx(ctx).Raw(`INSERT INTO journal_entries (tenant_id, kind, entry_date) VALUES (?, 'manual', '2026-01-01') RETURNING id`, tid).Scan(&id).Error)
		return tx(ctx).Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor) VALUES (?, ?, 0, ?, 5)`, tid, id, c.bank).Error
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "UNBALANCED_ENTRY")

	var id string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		e := entry(tid, journal.KindManual, jday(1, 1), journal.Line{AccountID: c.bank, AmountMinor: 100}, journal.Line{AccountID: c.sales, AmountMinor: -100})
		require.NoError(t, repo.Insert(ctx, e))
		id = e.ID
		return nil
	}))
	for name, q := range map[string]string{
		"update entry": `UPDATE journal_entries SET description = 'changed' WHERE id = ?`,
		"delete entry": `DELETE FROM journal_entries WHERE id = ?`,
		"update line":  `UPDATE journal_lines SET amount_minor = 1 WHERE entry_id = ?`,
		"delete line":  `DELETE FROM journal_lines WHERE entry_id = ?`,
	} {
		err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error { return tx(ctx).Exec(q, id).Error })
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "JOURNAL_APPEND_ONLY", name)
	}

	// A line on another shop's account is refused.
	_, otherCtx := newTestTenant()
	other := seedJournalChart(t, gdb, otherCtx, tenant.IDFromContext(otherCtx))
	err = tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return repo.Insert(ctx, entry(tid, journal.KindManual, jday(1, 1),
			journal.Line{AccountID: other.bank, AmountMinor: 100}, journal.Line{AccountID: c.sales, AmountMinor: -100}))
	})
	assert.ErrorIs(t, err, journal.ErrUnknownAccount)
}

func TestJournal_SourceAndOpening(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)
	src := journal.Source{Type: "sales_invoice", ID: "6f1d2c3b-0000-4000-8000-000000000001", Version: 1}

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		none, err := repo.FindBySource(ctx, src)
		require.NoError(t, err)
		assert.Nil(t, none)
		auto := entry(tid, journal.KindAuto, jday(2, 1), journal.Line{AccountID: c.bank, AmountMinor: 100}, journal.Line{AccountID: c.sales, AmountMinor: -100})
		auto.Source = &src
		require.NoError(t, repo.Insert(ctx, auto))
		found, err := repo.FindBySource(ctx, src)
		require.NoError(t, err)
		require.NotNil(t, found)
		assert.Equal(t, auto.ID, found.ID)
		assert.Equal(t, src, *found.Source)

		cur, err := repo.CurrentOpening(ctx)
		require.NoError(t, err)
		assert.Nil(t, cur)
		require.NoError(t, repo.LockOpening(ctx))
		open := entry(tid, journal.KindOpening, jday(1, 1), journal.Line{AccountID: c.bank, AmountMinor: 900}, journal.Line{AccountID: c.vat, AmountMinor: -900})
		require.NoError(t, repo.Insert(ctx, open))
		cur, err = repo.CurrentOpening(ctx)
		require.NoError(t, err)
		require.NotNil(t, cur)
		assert.Equal(t, open.ID, cur.ID)

		r, err := cur.Reverse(cur.Date, time.Now().UTC())
		require.NoError(t, err)
		require.NoError(t, repo.Insert(ctx, r))
		cur, err = repo.CurrentOpening(ctx)
		require.NoError(t, err)
		assert.Nil(t, cur)
		return nil
	}))

	// The same source version twice is refused.
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		dup := entry(tid, journal.KindAuto, jday(2, 1), journal.Line{AccountID: c.bank, AmountMinor: 100}, journal.Line{AccountID: c.sales, AmountMinor: -100})
		dup.Source = &src
		return repo.Insert(ctx, dup)
	})
	require.Error(t, err)
}

func TestJournal_AccountLinesAndTrialBalance(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		post := func(d time.Time, bank, sales, vat int64) {
			ls := []journal.Line{{AccountID: c.bank, AmountMinor: bank}, {AccountID: c.sales, AmountMinor: sales}}
			if vat != 0 {
				ls = append(ls, journal.Line{AccountID: c.vat, AmountMinor: vat})
			}
			require.NoError(t, repo.Insert(ctx, entry(tid, journal.KindManual, d, ls...)))
		}
		post(jday(1, 15), 1000, -1000, 0)
		post(jday(2, 10), 12100, -10000, -2100)
		post(jday(2, 20), 2420, -2000, -420)
		post(jday(3, 1), -500, 500, 0)
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		from, to := jday(2, 1), jday(2, 28)
		l, err := repo.AccountLines(ctx, journal.AccountQuery{AccountID: c.bank, From: &from, To: &to})
		require.NoError(t, err)
		assert.Equal(t, int64(1000), l.OpeningMinor)
		assert.Equal(t, 2, l.Total)
		assert.Equal(t, int64(14520), l.DebitMinor)
		assert.Equal(t, int64(0), l.CreditMinor)
		assert.Equal(t, int64(15520), l.ClosingMinor)
		require.Len(t, l.Lines, 2)
		assert.Equal(t, int64(13100), l.Lines[0].BalanceMinor)
		assert.Equal(t, int64(15520), l.Lines[1].BalanceMinor)
		assert.Equal(t, journal.KindManual, l.Lines[0].EntryKind)

		// From the year's start on, the opening counts only that year.
		ys := jday(2, 15)
		l, err = repo.AccountLines(ctx, journal.AccountQuery{AccountID: c.sales, From: &to, YearStart: &ys})
		require.NoError(t, err)
		assert.Equal(t, int64(-2000), l.OpeningMinor, "only the line on or after the year start")
		assert.Equal(t, int64(-1500), l.ClosingMinor)

		// Page 2 of one line still carries the running balance.
		l, err = repo.AccountLines(ctx, journal.AccountQuery{AccountID: c.bank, Page: 2, PerPage: 1})
		require.NoError(t, err)
		assert.Equal(t, 4, l.Total)
		require.Len(t, l.Lines, 1)
		assert.Equal(t, int64(13100), l.Lines[0].BalanceMinor)
		assert.Equal(t, int64(15020), l.ClosingMinor)

		tb, err := repo.TrialBalance(ctx, &from, &to, nil)
		require.NoError(t, err)
		require.Len(t, tb, 3, "rent has nothing")
		assert.Equal(t, journal.Balance{AccountID: c.bank, Code: "1100", Name: "Bank", Type: "liquid_assets", OpeningMinor: 1000, DebitMinor: 14520}, tb[0])
		assert.Equal(t, "1600", tb[1].Code, "in chart order")
		assert.Equal(t, int64(2520), tb[1].CreditMinor)
		assert.Equal(t, int64(-1000), tb[2].OpeningMinor)
		assert.Equal(t, int64(12000), tb[2].CreditMinor)
		var debit, credit, closing int64
		for _, b := range tb {
			debit, credit, closing = debit+b.DebitMinor, credit+b.CreditMinor, closing+b.ClosingMinor()
		}
		assert.Equal(t, debit, credit)
		assert.Zero(t, closing)

		all, err := repo.TrialBalance(ctx, nil, nil, nil)
		require.NoError(t, err)
		require.Len(t, all, 3)
		assert.Equal(t, int64(15520), all[0].DebitMinor)
		assert.Equal(t, int64(500), all[0].CreditMinor)
		return nil
	}))
}

func TestJournal_BalancesOnAndMovementsInReadEveryColumnInOnePass(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		post := func(kind journal.Kind, d time.Time, bank, sales int64) {
			require.NoError(t, repo.Insert(ctx, entry(tid, kind, d, journal.Line{AccountID: c.bank, AmountMinor: bank},
				journal.Line{AccountID: c.sales, AmountMinor: sales})))
		}
		post(journal.KindManual, jday(1, 15), 1000, -1000)
		post(journal.KindManual, jday(2, 10), 2000, -2000)
		post(journal.KindManual, jday(2, 28), -300, 300)
		post(journal.KindManual, jday(4, 1), 5000, -5000)
		// A closing entry moves the result; the profit and loss leaves it out.
		require.NoError(t, repo.Insert(ctx, entry(tid, journal.KindClosing, jday(2, 28), journal.Line{AccountID: c.sales, AmountMinor: 500},
			journal.Line{AccountID: c.rent, AmountMinor: -500})))
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		cols, err := repo.BalancesOn(ctx, []time.Time{jday(1, 31), jday(2, 28), jday(3, 31), jday(1, 1)})
		require.NoError(t, err)
		require.Len(t, cols, 4, "a column per date, in the order given")
		closing := func(col []journal.Balance, id string) int64 {
			for _, b := range col {
				if b.AccountID == id {
					return b.ClosingMinor()
				}
			}
			return 0
		}
		assert.Equal(t, int64(1000), closing(cols[0], c.bank))
		assert.Equal(t, int64(2700), closing(cols[1], c.bank))
		assert.Equal(t, int64(2700), closing(cols[2], c.bank), "nothing in March")
		assert.Equal(t, int64(-2200), closing(cols[2], c.sales), "the closing entry counts in a balance")
		assert.Empty(t, cols[3], "nothing before the first line")
		require.NotEmpty(t, cols[0])
		assert.Equal(t, "1100", cols[0][0].Code, "in chart order with the account's details")

		mv, err := repo.MovementsIn(ctx, []journal.Span{{From: jday(1, 1), To: jday(1, 31)}, {From: jday(2, 1), To: jday(2, 28)}, {From: jday(1, 1), To: jday(12, 31)}})
		require.NoError(t, err)
		require.Len(t, mv, 3)
		net := func(col []journal.Balance, id string) int64 {
			for _, b := range col {
				if b.AccountID == id {
					return b.DebitMinor - b.CreditMinor
				}
			}
			return 0
		}
		assert.Equal(t, int64(-1000), net(mv[0], c.sales))
		assert.Equal(t, int64(-1700), net(mv[1], c.sales))
		assert.Equal(t, int64(-7700), net(mv[2], c.sales))

		// The same figures as the one-column reads.
		one, err := repo.Movements(ctx, jday(2, 1), jday(2, 28))
		require.NoError(t, err)
		assert.Equal(t, net(one, c.sales), net(mv[1], c.sales))
		tb, err := repo.TrialBalance(ctx, nil, ptrTime(jday(2, 28)), nil)
		require.NoError(t, err)
		assert.Equal(t, closing(tb, c.bank), closing(cols[1], c.bank))
		return nil
	}))
}

func ptrTime(t time.Time) *time.Time { return &t }

// TestJournal_StatementColumnsFastAtVolume guards the plan of the
// balance sheet and the profit and loss account: a year by month next to
// the year before is one pass over two years of journal, and gives the
// figures the one-column reads give.
func TestJournal_StatementColumnsFastAtVolume(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)
	n := volume(20000, 500)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`WITH e AS (
				INSERT INTO journal_entries (tenant_id, kind, entry_date)
				SELECT ?, 'manual', DATE '2025-01-01' + (g % 730) FROM generate_series(1, ?) g
				RETURNING id)
			INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor)
			SELECT ?, e.id, p.pos, CASE p.pos WHEN 0 THEN ?::uuid ELSE ?::uuid END, CASE p.pos WHEN 0 THEN 1000 ELSE -1000 END
			FROM e CROSS JOIN (VALUES (0), (1)) p(pos)`, tid, n, tid, c.bank, c.sales).Error
	}))

	monthEnd := func(y, m int) time.Time { return time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC) }
	var dates []time.Time
	var spans []journal.Span
	for m := 1; m <= 12; m++ {
		for _, y := range []int{2026, 2025} {
			dates = append(dates, monthEnd(y, m))
			spans = append(spans, journal.Span{From: time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC), To: monthEnd(y, m)})
		}
	}
	spans = append(spans, journal.Span{From: jday(1, 1), To: jday(12, 31)}, journal.Span{From: jday(1, 1).AddDate(-1, 0, 0), To: jday(12, 31).AddDate(-1, 0, 0)})

	// One query per kind of column, each through the journal's indexes.
	plans := queryPlans(t, ctx, gdb, func(ctx context.Context) error {
		if _, err := repo.BalancesOn(ctx, dates); err != nil {
			return err
		}
		if _, err := repo.MovementsIn(ctx, spans); err != nil {
			return err
		}
		_, err := repo.ResultsByYear(ctx, dates)
		return err
	})
	assertNoSeqScan(t, plans, "journal_lines", "journal_entries")

	var cols, mv [][]journal.Balance
	var years []journal.YearResult
	start := time.Now()
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var err error
		if cols, err = repo.BalancesOn(ctx, dates); err != nil {
			return err
		}
		if mv, err = repo.MovementsIn(ctx, spans); err != nil {
			return err
		}
		years, err = repo.ResultsByYear(ctx, dates)
		return err
	}))
	elapsed := time.Since(start)
	assertNotSlow(t, elapsed, 1500*time.Millisecond, "24 balance sheet and 26 profit and loss columns, and the result per year, over %d entries", n)
	var split int64
	for _, y := range years {
		split += y.Amounts[0]
	}
	for _, b := range cols[0] {
		if b.AccountID == c.sales {
			assert.Equal(t, b.ClosingMinor(), split, "the years add up to the result on the date")
		}
	}

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		for _, i := range []int{0, 7, 23} {
			tb, err := repo.TrialBalance(ctx, nil, &dates[i], nil)
			require.NoError(t, err)
			require.Len(t, cols[i], len(tb), dates[i])
			for j := range tb {
				assert.Equal(t, tb[j].ClosingMinor(), cols[i][j].ClosingMinor(), dates[i])
			}
		}
		for _, i := range []int{0, 13, 25} {
			one, err := repo.Movements(ctx, spans[i].From, spans[i].To)
			require.NoError(t, err)
			require.Len(t, mv[i], len(one))
			for j := range one {
				assert.Equal(t, one[j].DebitMinor-one[j].CreditMinor, mv[i][j].DebitMinor-mv[i][j].CreditMinor, spans[i].From)
			}
		}
		return nil
	}))
	t.Logf("one pass: %s for 50 columns over %d entries", elapsed, n)
}
