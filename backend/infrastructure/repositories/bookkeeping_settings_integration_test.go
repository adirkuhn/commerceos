//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	periodsapp "github.com/adirkuhn/commerceos/application/periods"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func yearSpans(ys []periods.Year) []string {
	out := make([]string, len(ys))
	for i, y := range ys {
		out[i] = y.Start.Format(time.DateOnly) + ".." + y.End.Format(time.DateOnly)
	}
	return out
}

// A shop whose years start in July: the years are laid out from that
// month, the trial balance restarts the profit-and-loss accounts on 1 July,
// a month that would split a filed VAT period is refused, and a closed
// year keeps its days when the month changes again.
func TestBookkeepingSettings_fiscalYearStartMonth(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	c := seedJournalChart(t, gdb, ctx, tid)
	var result string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position, role)
			VALUES (?, '0500', 'Result', 'equity', 9, 'result') RETURNING id`, tid).Scan(&result).Error)
		return tx(ctx).Exec(`INSERT INTO chart_setups (tenant_id, set_up_at) VALUES (?, '2025-01-01')`, tid).Error
	}))
	journalRepo := repositories.NewJournalRepo(gdb)
	periodsRepo := repositories.NewPeriodsRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	out := &eventrecordtest.Outbox{}
	poster := journalapp.NewPoster(journalRepo, ledgerRepo, periodsRepo, out)
	journalSvc := journalapp.NewService(gdb, poster, journalRepo, journalRepo, periodsRepo)
	svc := periodsapp.NewService(periodsapp.Deps{DB: gdb, Store: periodsRepo, Poster: poster, Entries: journalRepo, Chart: ledgerRepo,
		Outbox: out, Now: func() time.Time { return pday(2026, 5, 10).Add(9 * time.Hour) }})

	sale := func(on time.Time, minor int64) {
		_, err := journalSvc.CreateManual(ctx, on, "", []journal.Line{{AccountID: c.bank, AmountMinor: minor}, {AccountID: c.sales, AmountMinor: -minor}})
		require.NoError(t, err)
	}
	sale(pday(2025, 3, 1), 1000)
	sale(pday(2025, 8, 1), 200)
	sale(pday(2026, 3, 1), 300)

	ov, err := svc.Overview(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, ov.StartMonth)
	assert.Equal(t, []string{"2025-01-01..2025-12-31", "2026-01-01..2026-12-31"}, yearSpans(ov.Years))

	ov, err = svc.SetStartMonth(ctx, 7)
	require.NoError(t, err)
	assert.Equal(t, 7, ov.StartMonth)
	assert.Equal(t, []string{"2025-01-01..2025-06-30", "2025-07-01..2026-06-30"}, yearSpans(ov.Years))
	again, err := periodsRepoStartMonth(ctx, gdb, periodsRepo)
	require.NoError(t, err)
	assert.Equal(t, 7, again, "stored")

	// From 1 March 2026 the year started on 1 July 2025: August's sale
	// opens on sales, March 2025's is carried to the result account.
	from := pday(2026, 3, 1)
	tb, err := journalSvc.TrialBalance(ctx, &from, nil)
	require.NoError(t, err)
	opening := map[string]int64{}
	for _, b := range tb {
		opening[b.AccountID] = b.OpeningMinor
	}
	assert.Equal(t, int64(-200), opening[c.sales])
	assert.Equal(t, int64(-1000), opening[result])

	// The first quarter of 2026 is filed: a year from February would start
	// inside it.
	_, err = svc.Overview(ctx)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`UPDATE vat_periods SET filed_at = NOW(), filed_boxes = '{}' WHERE end_date <= '2026-03-31'`).Error
	}))
	_, err = svc.SetStartMonth(ctx, 2)
	assert.ErrorIs(t, err, periods.ErrStartSplitsVAT)

	// Close the short first year, then go back to calendar years: it keeps
	// its days, the open year after it runs to 31 December.
	ov, err = svc.Overview(ctx)
	require.NoError(t, err)
	_, err = svc.Close(ctx, ov.Years[0].ID)
	require.NoError(t, err)
	ov, err = svc.SetStartMonth(ctx, 1)
	require.NoError(t, err)
	assert.Equal(t, []string{"2025-01-01..2025-06-30", "2025-07-01..2025-12-31", "2026-01-01..2026-12-31"}, yearSpans(ov.Years))
	assert.True(t, ov.Years[0].Closed())
}

func periodsRepoStartMonth(ctx context.Context, gdb *gorm.DB, repo *repositories.PeriodsRepo) (int, error) {
	var m int
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		var err error
		m, err = repo.StartMonth(ctx)
		return err
	})
	return m, err
}

// Ledger roles on a real chart: a role whose account has entries stays,
// a free one moves, one account holds one role.
func TestBookkeepingSettings_ledgerRoles(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	ctx = tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	c := seedJournalChart(t, gdb, ctx, tid)
	var deb, deb2 string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, tx(ctx).Exec(`UPDATE ledger_accounts SET role = 'sales' WHERE id = ?`, c.sales).Error)
		require.NoError(t, tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position, role)
			VALUES (?, '1300', 'Debtors', 'current_assets', 5, 'debtors') RETURNING id`, tid).Scan(&deb).Error)
		return tx(ctx).Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, position)
			VALUES (?, '1310', 'Debtors 2', 'current_assets', 6) RETURNING id`, tid).Scan(&deb2).Error
	}))
	journalRepo := repositories.NewJournalRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	out := &eventrecordtest.Outbox{}
	journalSvc := journalapp.NewService(gdb, journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), out),
		journalRepo, journalRepo, repositories.NewPeriodsRepo(gdb))
	_, err := journalSvc.CreateManual(ctx, pday(2026, 3, 1), "", []journal.Line{{AccountID: c.bank, AmountMinor: 100}, {AccountID: c.sales, AmountMinor: -100}})
	require.NoError(t, err)

	uc := appbookkeeping.NewLedgerRolesUseCase(gdb, ledgerRepo, out)
	list, err := uc.List(ctx)
	require.NoError(t, err)
	byRole := map[ledger.Role]appbookkeeping.RoleStatus{}
	for _, r := range list {
		byRole[r.Role] = r
	}
	assert.True(t, byRole[ledger.RoleSales].InUse)
	assert.False(t, byRole[ledger.RoleDebtors].InUse)
	assert.Nil(t, byRole[ledger.RoleSuspense].Account)

	got, err := uc.Assign(ctx, ledger.RoleDebtors, deb2)
	require.NoError(t, err)
	assert.Equal(t, deb2, got.Account.ID)
	_, err = uc.Assign(ctx, ledger.RoleSuspense, deb)
	require.NoError(t, err, "the old debtors account is free again")
	_, err = uc.Assign(ctx, ledger.RoleSales, c.rent)
	assert.ErrorIs(t, err, ledger.ErrRoleInUse)
	_, err = uc.Assign(ctx, ledger.RoleCreditors, deb2)
	assert.ErrorIs(t, err, ledger.ErrRoleAccountTaken)
}
