//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 316 marks the links of contacts merged into a record here
// (existing links read as added) and adds the contacts held for review;
// down drops both again.
func TestMigration316_Integration_mergedLinksAndReviews(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 315, goose.WithAllowMissing()))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	bypass()
	exec(`INSERT INTO moneybird_import_links (tenant_id, administration_id, kind, source_id, target_id) VALUES (?, '100', 'customer', '30', 'c-1')`, tid)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 316, goose.WithAllowMissing()))
	bypass()
	var merged bool
	require.NoError(t, db.Raw(`SELECT merged FROM moneybird_import_links WHERE tenant_id = ?`, tid).Scan(&merged).Error)
	assert.False(t, merged, "a link made before reads as added")
	exec(`INSERT INTO moneybird_import_reviews (tenant_id, administration_id, kind, source_id, candidate_id, contact)
		VALUES (?, '100', 'supplier', '31', gen_random_uuid(), '{"company_name": "Example Bakery B.V."}')`, tid)
	assert.Error(t, db.Exec(`UPDATE moneybird_import_reviews SET decision = 'merge'`).Error, "a decision has its time")
	bypass()

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 315, goose.WithAllowMissing()))
	bypass()
	var n int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'moneybird_import_links' AND column_name = 'merged'`).Scan(&n).Error)
	assert.Zero(t, n)
	require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'moneybird_import_reviews'`).Scan(&n).Error)
	assert.Zero(t, n)

	require.NoError(t, goose.Up(sqlDB, migrationsDir, goose.WithAllowMissing()))
}
