//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 315 counts every document posted before it as checked when
// it was last posted, so the first catch-up of changed documents after it
// does not look at all of them again.
func TestMigration315_Integration_postedDocumentsCountAsChecked(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 314))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var a, b string
	require.NoError(t, db.Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '1000', 'Bank', 'current_assets') RETURNING id`, tid).Scan(&a).Error)
	require.NoError(t, db.Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, '8000', 'Sales', 'revenue') RETURNING id`, tid).Scan(&b).Error)
	post := func(kind, sourceType string, version int, at string) {
		var id string
		q := `INSERT INTO journal_entries (tenant_id, kind, entry_date, description, source_type, source_id, source_version, created_at)
			VALUES (?, ?, DATE '2026-01-05', 'x', ?, '11111111-1111-1111-1111-111111111111', ?, ?::timestamptz) RETURNING id`
		var args []any
		if sourceType == "" {
			q = `INSERT INTO journal_entries (tenant_id, kind, entry_date, description, created_at)
				VALUES (?, ?, DATE '2026-01-05', 'x', ?::timestamptz) RETURNING id`
			args = []any{tid, kind, at}
		} else {
			args = []any{tid, kind, sourceType, version, at}
		}
		tx := db.Begin()
		require.NoError(t, tx.Exec(`SELECT set_config('app.current_tenant', 'bypass_rls', true)`).Error)
		require.NoError(t, tx.Raw(q, args...).Scan(&id).Error)
		require.NoError(t, tx.Exec(`INSERT INTO journal_lines (tenant_id, entry_id, position, ledger_account_id, amount_minor) VALUES (?, ?, 0, ?, 100), (?, ?, 1, ?, -100)`,
			tid, id, a, tid, id, b).Error)
		require.NoError(t, tx.Commit().Error)
	}
	post("auto", "sales_invoice", 1, "2026-01-05 10:00Z")
	post("auto", "sales_invoice", 2, "2026-01-06 10:00Z")
	post("manual", "", 0, "2026-01-07 10:00Z")

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 315))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var rows []struct {
		SourceType string
		CheckedAt  string
	}
	require.NoError(t, db.Raw(`SELECT source_type, to_char(checked_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') AS checked_at
		FROM posting_checks WHERE tenant_id = ?`, tid).Scan(&rows).Error)
	require.Len(t, rows, 1, "one document; a manual entry has none")
	assert.Equal(t, "sales_invoice", rows[0].SourceType)
	assert.Equal(t, "2026-01-06 10:00", rows[0].CheckedAt, "its last posting")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 314))
	var exists bool
	require.NoError(t, db.Raw(`SELECT to_regclass('posting_checks') IS NOT NULL`).Scan(&exists).Error)
	assert.False(t, exists)
	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 315))
}

// Migration 317 adds journal_entries.document_date, kept only on an
// automatic entry booked after its document's date; down drops it.
func TestMigration317_Integration_documentDate(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	insert := func(kind, entry, document string) error {
		tx := db.Begin()
		defer tx.Rollback()
		if err := tx.Exec(`SELECT set_config('app.current_tenant', 'bypass_rls', true)`).Error; err != nil {
			return err
		}
		q := `INSERT INTO journal_entries (tenant_id, kind, entry_date, description, document_date, source_type, source_id, source_version)
			VALUES (?, ?, ?::date, 'x', ?::date, 'sales_invoice', gen_random_uuid(), 1)`
		if kind != "auto" {
			q = `INSERT INTO journal_entries (tenant_id, kind, entry_date, description, document_date) VALUES (?, ?, ?::date, 'x', ?::date)`
		}
		return tx.Exec(q, tid, kind, entry, document).Error
	}
	assert.NoError(t, insert("auto", "2026-04-01", "2026-03-20"))
	assert.Error(t, insert("auto", "2026-04-01", "2026-04-01"), "only when the entry is booked after it")
	assert.Error(t, insert("manual", "2026-04-01", "2026-03-20"), "only on an automatic entry")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 316))
	var has bool
	require.NoError(t, db.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'journal_entries' AND column_name = 'document_date')`).Scan(&has).Error)
	assert.False(t, has)
	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 317))
}
