//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 20261214191500 lets a Revolut connection keep a signing key,
// alone while it waits for the API key; a consent never holds a key. Down
// drops the column and the connections still waiting for a key.
func TestMigrationBankConnectionSigningKey_Integration(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	exec := func(q string, args ...any) error { return db.Exec(q, args...).Error }
	count := func(q string, args ...any) int64 {
		var n int64
		require.NoError(t, db.Raw(q, args...).Scan(&n).Error, q)
		return n
	}
	revolut := func(key, signing string) error {
		return exec(`INSERT INTO bank_connections (tenant_id, provider, bank_name, key_encrypted, signing_key_encrypted)
			VALUES (?, 'revolut', 'Revolut Business', ?, ?)`, tid, key, signing)
	}
	require.NoError(t, exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`))

	assert.NoError(t, revolut("k", ""))
	assert.NoError(t, revolut("k", "s"))
	assert.NoError(t, revolut("", "s"), "waits for the API key")
	assert.Error(t, revolut("", ""), "a Revolut connection holds a key")
	assert.Error(t, exec(`INSERT INTO bank_connections (tenant_id, provider, bank_name, country, signing_key_encrypted)
		VALUES (?, 'enablebanking', 'Example Bank', 'NL', 's')`, tid), "a consent holds no key")
	assert.NoError(t, exec(`INSERT INTO bank_connections (tenant_id, provider, bank_name, country) VALUES (?, 'enablebanking', 'Example Bank', 'NL')`, tid))

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 20261214180000, goose.WithAllowMissing()))
	require.NoError(t, exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`))
	assert.Zero(t, count(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'bank_connections' AND column_name = 'signing_key_encrypted'`))
	assert.Equal(t, int64(2), count(`SELECT count(*) FROM bank_connections WHERE tenant_id = ? AND provider = 'revolut'`, tid), "the one waiting for its key is gone")
	assert.Error(t, exec(`INSERT INTO bank_connections (tenant_id, provider, bank_name) VALUES (?, 'revolut', 'Revolut Business')`, tid))

	require.NoError(t, goose.Up(sqlDB, migrationsDir, goose.WithAllowMissing()))
	require.NoError(t, exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`))
	assert.NoError(t, revolut("", "s"))
}
