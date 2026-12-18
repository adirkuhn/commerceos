//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestJournal_ResultsByYearSplitsTheResultNotClosedYet(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		// 2026 is a financial year of its own; 2025 has none set up and counts as its calendar year.
		require.NoError(t, tx(ctx).Exec(`INSERT INTO financial_years (tenant_id, start_date, end_date) VALUES (?, '2026-01-01', '2026-12-31')`, tid).Error)
		post := func(kind journal.Kind, at time.Time, lines ...journal.Line) {
			require.NoError(t, repo.Insert(ctx, entry(tid, kind, at, lines...)))
		}
		post(journal.KindManual, d(2025, 6, 1), journal.Line{AccountID: c.bank, AmountMinor: 1000}, journal.Line{AccountID: c.sales, AmountMinor: -1000})
		// 2025 closed: its result moves out of the profit and loss accounts.
		post(journal.KindClosing, d(2025, 12, 31), journal.Line{AccountID: c.sales, AmountMinor: 1000}, journal.Line{AccountID: c.vat, AmountMinor: -1000})
		post(journal.KindManual, d(2026, 2, 10), journal.Line{AccountID: c.bank, AmountMinor: 2000}, journal.Line{AccountID: c.sales, AmountMinor: -2000})
		post(journal.KindManual, d(2026, 3, 5), journal.Line{AccountID: c.rent, AmountMinor: 300}, journal.Line{AccountID: c.bank, AmountMinor: -300})
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		years, err := repo.ResultsByYear(ctx, []time.Time{d(2025, 12, 30), d(2026, 3, 31)})
		require.NoError(t, err)
		require.Len(t, years, 2)
		byStart := map[time.Time]journal.YearResult{}
		for _, y := range years {
			byStart[y.Start] = y
		}
		y25, y26 := byStart[d(2025, 1, 1)], byStart[d(2026, 1, 1)]
		assert.Equal(t, d(2025, 12, 31), y25.End, "a calendar year where none is set up")
		assert.Equal(t, []int64{-1000, 0}, y25.Amounts, "open before its closing entry, zero after")
		assert.Equal(t, d(2026, 12, 31), y26.End)
		assert.Equal(t, []int64{0, -1700}, y26.Amounts, "sales less rent, debit positive")
		return nil
	}))
}
