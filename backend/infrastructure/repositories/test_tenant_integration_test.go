//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// seedBooks gives tenantID a ledger account and a posted (balanced,
// append-only) journal entry plus an outbox message -- the rows whose
// triggers normally refuse any delete.
func seedBooks(t *testing.T, db *gorm.DB, tenantID string) {
	t.Helper()
	exec := func(sql string, args ...any) { require.NoError(t, db.Exec(sql, args...).Error) }
	accA, accB, entry := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO ledger_accounts (id, tenant_id, code, name, type) VALUES (?, ?, '1000', 'Bank', 'liquid_assets'), (?, ?, '8000', 'Sales', 'revenue')`, accA, tenantID, accB, tenantID)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO journal_entries (id, tenant_id, kind, entry_date) VALUES (?, ?, 'manual', '2026-01-05')`, entry, tenantID).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor) VALUES (?, ?, 0, ?, 1000), (?, ?, 1, ?, -1000)`,
			tenantID, entry, accA, tenantID, entry, accB).Error
	}))
	exec(`INSERT INTO outbox_messages (event_id, subject, payload, occurred_at) VALUES (?, 'test.seeded', jsonb_build_object('tenant_id', ?::text), NOW())`, uuid.NewString(), tenantID)
}

func countTenantRows(t *testing.T, db *gorm.DB, tenantID string) int64 {
	t.Helper()
	var total int64
	for _, table := range []string{"tenant_settings", "ledger_accounts", "journal_entries", "journal_lines"} {
		var n int64
		require.NoError(t, db.Raw(`SELECT count(*) FROM `+table+` WHERE tenant_id = ?`, tenantID).Scan(&n).Error)
		total += n
	}
	var n int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM outbox_messages WHERE payload->>'tenant_id' = ?`, tenantID).Scan(&n).Error)
	return total + n
}

func TestTestTenantRepo_createMarksTheShopAsATest(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewTestTenantRepo(db)
	id := uuid.NewString()

	require.NoError(t, repo.Create(context.Background(), id, ""))

	var isTest bool
	require.NoError(t, db.Raw(`SELECT is_test FROM tenant_settings WHERE tenant_id = ?`, id).Scan(&isTest).Error)
	assert.True(t, isTest)
}

func TestTestTenantRepo_createSetsTheShopsTimezone(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewTestTenantRepo(db)
	id := uuid.NewString()

	require.NoError(t, repo.Create(context.Background(), id, "Europe/Amsterdam"))

	var zone string
	require.NoError(t, db.Raw(`SELECT timezone FROM tenant_settings WHERE tenant_id = ?`, id).Scan(&zone).Error)
	assert.Equal(t, "Europe/Amsterdam", zone, "the shop counts its days where the e2e tests do")
}

func TestTestTenantRepo_purgeRemovesEveryRowOfATestShopOnly(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewTestTenantRepo(db)
	test, other := uuid.NewString(), uuid.NewString()
	require.NoError(t, repo.Create(context.Background(), test, ""))
	require.NoError(t, db.Exec(`INSERT INTO tenant_settings (tenant_id) VALUES (?)`, other).Error)
	seedBooks(t, db, test)
	seedBooks(t, db, other)
	before := countTenantRows(t, db, other)

	report, err := repo.Purge(context.Background(), test, false)

	require.NoError(t, err)
	assert.Positive(t, report.Rows)
	assert.Zero(t, countTenantRows(t, db, test))
	assert.Equal(t, before, countTenantRows(t, db, other))

	// The triggers are back on afterwards: the other shop's journal still
	// refuses a delete.
	err = db.Exec(`DELETE FROM journal_lines WHERE tenant_id = ?`, other).Error
	assert.Error(t, err)
}

func TestTestTenantRepo_dryRunChangesNothing(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewTestTenantRepo(db)
	id := uuid.NewString()
	require.NoError(t, repo.Create(context.Background(), id, ""))
	seedBooks(t, db, id)
	before := countTenantRows(t, db, id)

	report, err := repo.Purge(context.Background(), id, true)

	require.NoError(t, err)
	assert.Equal(t, before, report.Rows)
	assert.Equal(t, before, countTenantRows(t, db, id))
}

func TestTestTenantRepo_purgeRefusesARealShop(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewTestTenantRepo(db)
	real := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO tenant_settings (tenant_id) VALUES (?)`, real).Error)
	seedBooks(t, db, real)
	before := countTenantRows(t, db, real)

	_, err := repo.Purge(context.Background(), real, false)
	assert.ErrorIs(t, err, repositories.ErrNotATestTenant)

	_, err = repo.Purge(context.Background(), uuid.NewString(), false)
	assert.ErrorIs(t, err, repositories.ErrNotATestTenant)
	assert.Equal(t, before, countTenantRows(t, db, real))
}

func TestTestTenantFlag_theAppRoleCannotSetIt(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	id := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO tenant_settings (tenant_id) VALUES (?)`, id).Error)

	err := app.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT set_config('app.current_tenant', ?, true)`, id).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE tenant_settings SET is_test = true WHERE tenant_id = ?`, id).Error
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "TEST_TENANT_FLAG_OWNER_ONLY")

	err = app.Transaction(func(tx *gorm.DB) error {
		fresh := uuid.NewString()
		if err := tx.Exec(`SELECT set_config('app.current_tenant', ?, true)`, fresh).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO tenant_settings (tenant_id, is_test) VALUES (?, true)`, fresh).Error
	})
	require.Error(t, err)
}
