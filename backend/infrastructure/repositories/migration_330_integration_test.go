//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 330 gives the RGS accounts set up with a number that lost
// its leading zero the scheme's number, unless the shop renumbered the
// account or the right number is taken.
func TestMigration330_Integration_rgsLeadingZeros(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	shop, _ := newTestTenant()
	taken, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 329))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy) VALUES
		(?, '509041', 'Privé-onttrekking contanten', 'equity', 'BEivKapPoc'),
		(?, '215015', 'Actuele kostprijs', 'fixed_assets', 'BMvaBeiAkp'),
		(?, '7777', 'Renumbered', 'equity', 'BEivKapPng'),
		(?, '509042', 'Own account', 'equity', '')`, shop, shop, shop, shop)
	exec(`INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy) VALUES
		(?, '509041', 'Privé-onttrekking contanten', 'equity', 'BEivKapPoc'),
		(?, '0509041', 'Already there', 'equity', '')`, taken, taken)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 330))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	codes := func(tid string) map[string]string {
		var rows []struct{ Name, Code string }
		require.NoError(t, db.Raw(`SELECT name, code FROM ledger_accounts WHERE tenant_id = ?`, tid).Scan(&rows).Error)
		out := map[string]string{}
		for _, r := range rows {
			out[r.Name] = r.Code
		}
		return out
	}
	got := codes(shop)
	assert.Equal(t, "0509041", got["Privé-onttrekking contanten"])
	assert.Equal(t, "0215015", got["Actuele kostprijs"])
	assert.Equal(t, "7777", got["Renumbered"], "a number the shop chose stays")
	assert.Equal(t, "509042", got["Own account"], "an account not from the scheme stays")
	assert.Equal(t, "509041", codes(taken)["Privé-onttrekking contanten"], "the right number is taken")

	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
