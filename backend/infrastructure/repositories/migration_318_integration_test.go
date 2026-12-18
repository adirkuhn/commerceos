//go:build integration

package repositories_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 318 takes the Moneybird import off the scheduled jobs (it has
// a lane of its own) and adds the saved token, one per shop, under RLS;
// down puts the job back and drops the table.
func TestMigration318_Integration_importLaneAndSavedToken(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	mig := newMigrator(t, dsn)
	mig.DownTo(317)

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	scalar := func(q string, args ...any) int64 {
		var n int64
		require.NoError(t, db.Raw(q, args...).Scan(&n).Error, q)
		return n
	}
	assert.Equal(t, int64(1), scalar(`SELECT count(*) FROM scheduled_jobs WHERE job_key = 'moneybird_import'`))

	mig.UpTo(318)
	assert.Zero(t, scalar(`SELECT count(*) FROM scheduled_jobs WHERE job_key = 'moneybird_import'`))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`INSERT INTO moneybird_import_settings (tenant_id, token_encrypted) VALUES (?, 'sealed')`, tid)
	assert.Error(t, db.Exec(`INSERT INTO moneybird_import_settings (tenant_id, token_encrypted) VALUES (gen_random_uuid(), '')`).Error, "no empty token")
	assert.Equal(t, int64(1), scalar(`SELECT count(*) FROM pg_policies WHERE tablename = 'moneybird_import_settings' AND policyname = 'tenant_isolation'`))

	mig.DownTo(317)
	assert.Equal(t, int64(1), scalar(`SELECT count(*) FROM scheduled_jobs WHERE job_key = 'moneybird_import'`))
	assert.Zero(t, scalar(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'moneybird_import_settings'`))
}
