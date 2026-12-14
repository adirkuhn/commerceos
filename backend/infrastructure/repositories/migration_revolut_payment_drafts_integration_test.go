//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 20261214201500 lets a payment batch be a Revolut payment draft
// and keeps the shop's Revolut draft settings; the paying account is
// forgotten, not the settings, when the account goes. Down drops the
// Revolut batches and the columns.
func TestMigrationRevolutPaymentDrafts_Integration(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	exec := func(q string, args ...any) error { return db.Exec(q, args...).Error }
	scalar := func(q string, args ...any) string {
		var s string
		require.NoError(t, db.Raw(q, args...).Scan(&s).Error, q)
		return s
	}
	require.NoError(t, exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`))
	acc := scalar(`INSERT INTO financial_accounts (tenant_id, name, kind, currency) VALUES (?, 'Revolut EUR', 'bank', 'EUR') RETURNING id`, tid)
	batch := func(method, draftID string, exported bool) error {
		at := "NULL"
		if exported {
			at = "NOW()"
		}
		return exec(`INSERT INTO payment_batches (tenant_id, account_id, execution_date, method, revolut_draft_id, exported_at)
			VALUES (?, ?, '2026-12-15', ?, ?, `+at+`)`, tid, acc, method, draftID)
	}

	assert.NoError(t, batch("sepa_file", "", false))
	assert.NoError(t, batch("revolut_draft", "", false), "Revolut did not answer yet")
	assert.NoError(t, batch("revolut_draft", "draft-1", true))
	assert.Error(t, batch("revolut_draft", "draft-2", false), "a draft id comes with the time Revolut made it")
	assert.Error(t, batch("sepa_file", "draft-3", true), "a file has no Revolut draft")
	assert.Error(t, batch("cheque", "", false))

	require.NoError(t, exec(`INSERT INTO bank_connection_settings (tenant_id, revolut_drafts, revolut_drafts_account_id) VALUES (?, TRUE, ?)`, tid, acc))
	require.NoError(t, exec(`DELETE FROM payment_batches WHERE tenant_id = ?`, tid))
	require.NoError(t, exec(`DELETE FROM financial_accounts WHERE id = ?`, acc))
	assert.Equal(t, "true", scalar(`SELECT revolut_drafts::text FROM bank_connection_settings WHERE tenant_id = ?`, tid), "the settings stay")
	assert.Equal(t, "", scalar(`SELECT COALESCE(revolut_drafts_account_id::text, '') FROM bank_connection_settings WHERE tenant_id = ?`, tid))

	acc = scalar(`INSERT INTO financial_accounts (tenant_id, name, kind, currency) VALUES (?, 'Revolut EUR', 'bank', 'EUR') RETURNING id`, tid)
	require.NoError(t, batch("revolut_draft", "draft-1", true))
	require.NoError(t, batch("sepa_file", "", false))
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 20261214191500, goose.WithAllowMissing()))
	require.NoError(t, exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`))
	assert.Equal(t, "1", scalar(`SELECT count(*)::text FROM payment_batches WHERE tenant_id = ?`, tid), "the Revolut batch is gone, the file stays")
	assert.Equal(t, "0", scalar(`SELECT count(*)::text FROM information_schema.columns WHERE table_name IN ('payment_batches', 'bank_connection_settings')
		AND column_name IN ('method', 'revolut_draft_id', 'revolut_drafts', 'revolut_drafts_account_id')`))

	require.NoError(t, goose.Up(sqlDB, migrationsDir, goose.WithAllowMissing()))
}
