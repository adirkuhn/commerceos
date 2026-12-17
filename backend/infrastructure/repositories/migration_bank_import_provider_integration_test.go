//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 20261218160000 records which provider a live connection's
// reading came through (#119). Readings since the account's current
// connection was made are given its provider; older ones, from a
// connection since removed, and statement files stay without one.
func TestMigrationBankImportProvider_Integration(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 20261218155959, goose.WithAllowMissing()))

	var account, conn string
	require.NoError(t, db.Raw(`INSERT INTO financial_accounts (tenant_id, name, kind, currency) VALUES (?, 'Bank', 'bank', 'EUR') RETURNING id`, tid).Scan(&account).Error)
	require.NoError(t, db.Raw(`INSERT INTO bank_connections (tenant_id, provider, bank_name, key_encrypted, created_at)
		VALUES (?, 'revolut', 'Revolut', 'sealed', '2026-11-01') RETURNING id`, tid).Scan(&conn).Error)
	require.NoError(t, db.Exec(`INSERT INTO bank_connection_accounts (tenant_id, connection_id, account_id, external_id) VALUES (?, ?, ?, 'ext')`, tid, conn, account).Error)
	imp := func(format, at string) string {
		var id string
		require.NoError(t, db.Raw(`INSERT INTO bank_imports (tenant_id, account_id, format, added, skipped, created_at) VALUES (?, ?, ?, 0, 0, ?) RETURNING id`,
			tid, account, format, at).Scan(&id).Error)
		return id
	}
	before, since, file := imp("api", "2026-10-01"), imp("api", "2026-11-02"), imp("csv", "2026-11-03")

	require.NoError(t, goose.Up(sqlDB, migrationsDir, goose.WithAllowMissing()))
	provider := func(id string) string {
		var p *string
		require.NoError(t, db.Raw(`SELECT provider FROM bank_imports WHERE id = ?`, id).Scan(&p).Error)
		if p == nil {
			return ""
		}
		return *p
	}
	assert.Equal(t, "", provider(before), "read through a connection since removed")
	assert.Equal(t, "revolut", provider(since))
	assert.Equal(t, "", provider(file))
	assert.Error(t, db.Exec(`UPDATE bank_imports SET provider = 'revolut' WHERE id = ?`, file).Error, "a file has no provider")
}
