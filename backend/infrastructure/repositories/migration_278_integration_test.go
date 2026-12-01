//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 278 lets a type of document have several named layouts, one
// its default, and lets a document pick one of its own type's. Down keeps
// each type's default.
func TestMigration278_Integration_namedLayoutsPerKind(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tenantID, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 277))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	bypass()
	exec(`INSERT INTO document_layouts (tenant_id, kind, style, accent_color, font, logo_side, address_side)
		VALUES (?, 'invoice', 'modern', '#0f766e', 'sans', 'left', 'left')`, tenantID)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 278))
	bypass()

	var kept struct {
		ID        string
		Name      string
		IsDefault bool
	}
	require.NoError(t, db.Raw(`SELECT id, name, is_default FROM document_layouts WHERE tenant_id = ?`, tenantID).Scan(&kept).Error)
	assert.Equal(t, "Main", kept.Name)
	assert.True(t, kept.IsDefault, "the type's only layout is its default")

	insert := func(kind, name string, def bool) (string, error) {
		var id string
		err := db.Raw(`INSERT INTO document_layouts (tenant_id, kind, name, is_default, style, accent_color, font, logo_side, address_side)
			VALUES (?, ?, ?, ?, 'classic', '#000000', 'sans', 'left', 'left') RETURNING id`, tenantID, kind, name, def).Scan(&id).Error
		return id, err
	}
	second, err := insert("invoice", "Second", false)
	require.NoError(t, err, "several layouts per type")
	_, err = insert("invoice", "second", false)
	assert.Error(t, err, "names are unique per type, whatever the case")
	bypass()
	_, err = insert("invoice", "Third", true)
	assert.Error(t, err, "one default per type")
	bypass()
	quote, err := insert("quote", "Main", true)
	require.NoError(t, err, "the same name in another type")

	exec(`INSERT INTO invoices (tenant_id, status, currency, language, bill_to_name, layout_id) VALUES (?, 'draft', 'EUR', 'en', 'Jan Voorbeeld', ?)`,
		tenantID, second)
	err = db.Exec(`INSERT INTO invoices (tenant_id, status, currency, language, bill_to_name, layout_id) VALUES (?, 'draft', 'EUR', 'en', 'Jan Voorbeeld', ?)`,
		tenantID, quote).Error
	require.Error(t, err)
	assert.Contains(t, err.Error(), "LAYOUT_WRONG_KIND", "an invoice picks an invoice layout only")
	bypass()

	exec(`DELETE FROM document_layouts WHERE id = ?`, second)
	var left int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM invoices WHERE tenant_id = ? AND layout_id IS NULL`, tenantID).Scan(&left).Error)
	assert.Equal(t, 1, left, "a deleted layout leaves its documents on the default")

	exec(`INSERT INTO document_layouts (tenant_id, kind, name, style, accent_color, font, logo_side, address_side)
		VALUES (?, 'invoice', 'Extra', 'classic', '#000000', 'sans', 'left', 'left')`, tenantID)
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 277))
	bypass()
	var kinds []string
	require.NoError(t, db.Raw(`SELECT kind FROM document_layouts WHERE tenant_id = ? ORDER BY kind`, tenantID).Scan(&kinds).Error)
	assert.Equal(t, []string{"invoice", "quote"}, kinds, "down keeps each type's default")
	exec(`DELETE FROM invoices WHERE tenant_id = ?`, tenantID)
	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 278))
}
