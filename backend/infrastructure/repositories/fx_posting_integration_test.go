//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// A line of a document in another currency keeps its own amount, and its
// reversal turns it too.
func TestJournal_Integration_foreignAmounts(t *testing.T) {
	gdb := newIntegrationDB(t)
	repo := repositories.NewJournalRepo(gdb)
	tid, ctx := newTestTenant()
	c := seedJournalChart(t, gdb, ctx, tid)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		e := entry(tid, journal.KindManual, jday(3, 2),
			journal.Line{AccountID: c.bank, AmountMinor: 11000, ForeignCurrency: "USD", ForeignAmountMinor: 12100},
			journal.Line{AccountID: c.sales, AmountMinor: -11000})
		require.NoError(t, repo.Insert(ctx, e))

		got, err := repo.Get(ctx, e.ID)
		require.NoError(t, err)
		assert.Equal(t, "USD", got.Lines[0].ForeignCurrency)
		assert.Equal(t, int64(12100), got.Lines[0].ForeignAmountMinor)
		assert.Empty(t, got.Lines[1].ForeignCurrency)

		r, err := got.Reverse(jday(3, 31), time.Now().UTC())
		require.NoError(t, err)
		require.NoError(t, repo.Insert(ctx, r))
		back, err := repo.Get(ctx, r.ID)
		require.NoError(t, err)
		assert.Equal(t, int64(-12100), back.Lines[0].ForeignAmountMinor)
		return nil
	}))
}

// Migration 311 gives charts set up before it an exchange result account:
// an RGS chart's own when it has one, else a new one on a free number.
func TestMigration311_Integration_exchangeResultForExistingCharts(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	plain, _ := newTestTenant()
	rgs, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 310))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`INSERT INTO chart_setups (tenant_id, scheme) VALUES (?, ''), (?, 'nl-rgs-3.8')`, plain, rgs)
	exec(`INSERT INTO ledger_accounts (tenant_id, code, name, type, role) VALUES (?, '4950', 'Taken', 'expenses', ''), (?, '1300', 'Debtors', 'current_assets', 'debtors')`, plain, plain)
	var own string
	require.NoError(t, db.Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy) VALUES (?, '8407010', 'Valutakoersverschillen', 'financial', 'WFbeWisWis') RETURNING id`, rgs).Scan(&own).Error)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 311))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	var got struct {
		ID, Code, Name, Type string
	}
	require.NoError(t, db.Raw(`SELECT id, code, name, type FROM ledger_accounts WHERE tenant_id = ? AND role = 'exchange_result'`, plain).Scan(&got).Error)
	assert.Equal(t, "4951", got.Code, "4950 was taken")
	assert.Equal(t, "Exchange differences", got.Name)
	assert.Equal(t, "financial", got.Type)
	require.NoError(t, db.Raw(`SELECT id FROM ledger_accounts WHERE tenant_id = ? AND role = 'exchange_result'`, rgs).Scan(&got.ID).Error)
	assert.Equal(t, own, got.ID, "the RGS chart's own account")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 310))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var roles int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM ledger_accounts WHERE role = 'exchange_result'`).Scan(&roles).Error)
	assert.Zero(t, roles)
	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 311))
}
