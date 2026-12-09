//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/vat"
)

// Migration 297 gives shops set up with the Dutch codes before EU
// services had a code of their own that code, named in the shop's
// language, after their other codes. Other shops are left alone.
func TestMigration297_Integration_euServicesCode(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	dutch, _ := newTestTenant()
	other, _ := newTestTenant()
	done, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 296))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	bypass()
	exec(`INSERT INTO tenant_settings (tenant_id, language) VALUES (?, 'nl')`, dutch)
	exec(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, position)
		VALUES (?, 'sales_eu', 'Btw verlegd (EU)', 'sales', 0, '["3b"]', 4), (?, 'sales_high', '21% btw', 'sales', 2100, '["1a"]', 9)`, dutch, dutch)
	exec(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, position) VALUES (?, '', 'Own', 'sales', 2100, 0)`, other)
	exec(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, position)
		VALUES (?, 'sales_eu', 'x', 'sales', 0, '["3b"]', 0), (?, 'sales_eu_services', 'Kept', 'sales', 0, '["3b"]', 1)`, done, done)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 297))
	bypass()

	var got []struct {
		Name     string
		Kind     string
		Boxes    string
		Position int
		Active   bool
	}
	require.NoError(t, db.Raw(`SELECT name, kind, boxes::text AS boxes, position, active FROM vat_codes WHERE tenant_id = ? AND key = 'sales_eu_services'`, dutch).Scan(&got).Error)
	require.Len(t, got, 1)
	seed := map[string]vat.Code{}
	for _, c := range vat.SeedFor("NL", "nl") {
		seed[c.Key] = c
	}
	assert.Equal(t, seed["sales_eu_services"].Name, got[0].Name, "named as the seed names it in the shop's language")
	assert.Equal(t, "sales", got[0].Kind)
	assert.JSONEq(t, `["3b"]`, got[0].Boxes)
	assert.Equal(t, 10, got[0].Position, "after the shop's codes")
	assert.True(t, got[0].Active)

	count := func(tid string) (n int64) {
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM vat_codes WHERE tenant_id = ? AND key = 'sales_eu_services'`, tid).Scan(&n).Error)
		return n
	}
	assert.Zero(t, count(other), "a shop without the Dutch codes gets none")
	assert.Equal(t, int64(1), count(done), "a shop that has it keeps its own")

	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
