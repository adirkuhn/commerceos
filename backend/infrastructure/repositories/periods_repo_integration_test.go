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
	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func pday(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestPeriods_closeLockReopenAndTrialBalance(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	c := seedJournalChart(t, gdb, ctx, tid)
	var result string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position, role)
			VALUES (?, '0500', 'Result', 'equity', 9, 'result') RETURNING id`, tid).Scan(&result).Error)
		return tx(ctx).Exec(`INSERT INTO chart_setups (tenant_id, set_up_at) VALUES (?, '2025-03-10')`, tid).Error
	}))

	journalRepo := repositories.NewJournalRepo(gdb)
	periodsRepo := repositories.NewPeriodsRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	out := &eventrecordtest.Outbox{}
	poster := journalapp.NewPoster(journalRepo, ledgerRepo, periodsRepo, out)
	journalSvc := journalapp.NewService(gdb, poster, journalRepo, journalRepo, periodsRepo)
	now := pday(2026, 5, 10).Add(9 * time.Hour)
	svc := periodsapp.NewService(periodsapp.Deps{DB: gdb, Store: periodsRepo, Poster: poster, Entries: journalRepo, Chart: ledgerRepo,
		Outbox: out, Now: func() time.Time { return now }})

	// 2025: sold 1000, paid 400 rent.
	_, err := journalSvc.CreateManual(ctx, pday(2025, 3, 1), "", []journal.Line{{AccountID: c.bank, AmountMinor: 1000}, {AccountID: c.sales, AmountMinor: -1000}})
	require.NoError(t, err)
	_, err = journalSvc.CreateManual(ctx, pday(2025, 6, 1), "", []journal.Line{{AccountID: c.rent, AmountMinor: 400}, {AccountID: c.bank, AmountMinor: -400}})
	require.NoError(t, err)
	// 2026: sold 300.
	_, err = journalSvc.CreateManual(ctx, pday(2026, 2, 1), "", []journal.Line{{AccountID: c.bank, AmountMinor: 300}, {AccountID: c.sales, AmountMinor: -300}})
	require.NoError(t, err)

	ov, err := svc.Overview(ctx)
	require.NoError(t, err)
	require.Len(t, ov.Years, 2)
	assert.Equal(t, pday(2025, 3, 1), ov.Years[0].Start, "the first entry is before the chart was set up")
	assert.Len(t, ov.VAT, 6, "quarters from March 2025 through June 2026")
	y25 := ov.Years[0].ID

	// Before closing, 2026's trial balance carries 2025's result on the
	// result account and starts the profit-and-loss accounts at zero.
	from := pday(2026, 1, 1)
	tb, err := journalSvc.TrialBalance(ctx, &from, nil)
	require.NoError(t, err)
	opening := map[string]int64{}
	var sum int64
	for _, b := range tb {
		opening[b.AccountID] = b.OpeningMinor
		sum += b.OpeningMinor
	}
	assert.Zero(t, sum, "the opening balances still balance")
	assert.Equal(t, int64(-600), opening[result])
	assert.Zero(t, opening[c.sales])
	assert.Equal(t, int64(600), opening[c.bank])

	p, err := svc.ClosingPreview(ctx, y25)
	require.NoError(t, err)
	assert.Equal(t, int64(600), p.ResultMinor)

	// A filed VAT return after the year does not stop closing it.
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE vat_periods SET filed_at = NOW(), filed_boxes = '{}' WHERE end_date = '2026-03-31'`).Error
	}))
	_, err = svc.Close(ctx, y25)
	require.NoError(t, err)

	lock, err := svc.Lock(ctx)
	require.NoError(t, err)
	assert.Equal(t, pday(2026, 3, 31), *lock.Date())

	// The trigger refuses an entry in a locked period even past the
	// poster.
	err = tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return journalRepo.Insert(ctx, entry(tid, journal.KindManual, pday(2026, 3, 31),
			journal.Line{AccountID: c.bank, AmountMinor: 1}, journal.Line{AccountID: c.sales, AmountMinor: -1}))
	})
	assert.ErrorIs(t, err, periods.ErrLocked)
	_, err = journalSvc.CreateManual(ctx, pday(2025, 7, 1), "", []journal.Line{{AccountID: c.bank, AmountMinor: 1}, {AccountID: c.sales, AmountMinor: -1}})
	assert.ErrorIs(t, err, periods.ErrLocked)
	_, err = journalSvc.CreateManual(ctx, pday(2026, 4, 1), "", []journal.Line{{AccountID: c.bank, AmountMinor: 1}, {AccountID: c.sales, AmountMinor: -1}})
	require.NoError(t, err, "the first open day")

	// After closing, 2026 opens with the result on the result account
	// through the closing entry.
	tb, err = journalSvc.TrialBalance(ctx, &from, nil)
	require.NoError(t, err)
	for _, b := range tb {
		if b.AccountID == result {
			assert.Equal(t, int64(-600), b.OpeningMinor)
		}
	}

	// A closed year keeps its days; years do not overlap.
	err = tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`DELETE FROM financial_years WHERE id = ?`, y25).Error
	})
	assert.ErrorContains(t, err, "PERIOD_LOCKED")
	err = tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO financial_years (tenant_id, start_date, end_date) VALUES (?, '2026-06-01', '2027-05-31')`, tid).Error
	})
	assert.ErrorContains(t, err, "PERIOD_OVERLAP")

	// Reopening reverses the closing entry on the year's last day, though
	// a later VAT period is filed.
	_, err = svc.Reopen(ctx, y25)
	require.NoError(t, err)
	closings, _, err := journalSvc.List(ctx, journal.Filter{Kind: journal.KindClosing})
	require.NoError(t, err)
	require.Len(t, closings, 1)
	assert.NotEmpty(t, closings[0].ReversedByID)
	lock, err = svc.Lock(ctx)
	require.NoError(t, err)
	assert.Nil(t, lock.YearsTo)

	// A filed VAT period inside the year blocks reopening it again.
	_, err = svc.Close(ctx, y25)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE vat_periods SET filed_at = NOW(), filed_boxes = '{}' WHERE end_date = '2025-12-31'`).Error
	}))
	_, err = svc.Reopen(ctx, y25)
	assert.ErrorIs(t, err, periods.ErrVATFiledInYear)

	assert.Contains(t, out.Subjects(), "bookkeeping.financial_year.closed")
	assert.Contains(t, out.Subjects(), "bookkeeping.financial_year.reopened")
}

func TestPeriods_frequencyChangeKeepsFiledPeriods(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO chart_setups (tenant_id, set_up_at) VALUES (?, '2026-01-05')`, tid).Error
	}))
	repo := repositories.NewPeriodsRepo(gdb)
	journalRepo := repositories.NewJournalRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	out := &eventrecordtest.Outbox{}
	svc := periodsapp.NewService(periodsapp.Deps{DB: gdb, Store: repo, Poster: journalapp.NewPoster(journalRepo, ledgerRepo, repo, out),
		Entries: journalRepo, Chart: ledgerRepo, Outbox: out, Now: func() time.Time { return pday(2026, 5, 2) }})

	ov, err := svc.Overview(ctx)
	require.NoError(t, err)
	require.Len(t, ov.VAT, 2)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE vat_periods SET filed_at = NOW(), filed_boxes = '{}' WHERE end_date = '2026-03-31'`).Error
	}))
	ov, err = svc.SetFrequency(ctx, periods.Monthly)
	require.NoError(t, err)
	assert.Equal(t, periods.Monthly, ov.Frequency)
	require.Len(t, ov.VAT, 3)
	assert.Equal(t, periods.Quarterly, ov.VAT[0].Frequency, "the filed quarter stays")
	assert.Equal(t, pday(2026, 1, 5), ov.VAT[0].Start)
	assert.Equal(t, pday(2026, 4, 30), ov.VAT[1].End)
	assert.Equal(t, pday(2026, 5, 31), ov.VAT[2].End)
}
