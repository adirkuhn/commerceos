//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 274 gives each layout one type of document: a layout that was
// the default for several types is copied for each, one that was the
// default for none is dropped, and documents lose their own pick. Down
// brings back the defaults.
func TestMigration274_Integration_aLayoutPerKind(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tenantID, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 273))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	insert := func(name, style string) string {
		var id string
		require.NoError(t, db.Raw(`INSERT INTO document_layouts (tenant_id, name, style, accent_color, font, logo_side, address_side, footer)
			VALUES (?, ?, ?, '#0f766e', 'sans', 'left', 'left', 'Thanks') RETURNING id`, tenantID, name, style).Scan(&id).Error)
		return id
	}
	shared, own, unused := insert("Shared", "modern"), insert("Own", "compact"), insert("Unused", "classic")
	exec(`INSERT INTO document_layout_defaults (tenant_id, kind, layout_id) VALUES (?, 'quote', ?), (?, 'invoice', ?), (?, 'order', ?)`,
		tenantID, shared, tenantID, shared, tenantID, own)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 274))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	var rows []struct {
		ID    string
		Kind  string
		Style string
	}
	require.NoError(t, db.Raw(`SELECT id, kind, style FROM document_layouts WHERE tenant_id = ? ORDER BY kind`, tenantID).Scan(&rows).Error)
	require.Len(t, rows, 3, "the unused layout is gone, the shared one copied")
	byKind := map[string]string{}
	for _, r := range rows {
		byKind[r.Kind] = r.Style
		assert.NotEqual(t, unused, r.ID)
	}
	assert.Equal(t, map[string]string{"invoice": "modern", "order": "compact", "quote": "modern"}, byKind)

	var columns int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM information_schema.columns
		WHERE column_name = 'layout_id' AND table_name IN ('invoices', 'quotes', 'sales_orders', 'recurring_invoices')`).Scan(&columns).Error)
	assert.Zero(t, columns)

	err = db.Exec(`INSERT INTO document_layouts (tenant_id, kind, style, accent_color, font, logo_side, address_side)
		VALUES (?, 'order', 'classic', '#000000', 'sans', 'left', 'left')`, tenantID).Error
	assert.Error(t, err, "one layout per kind")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 273))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	var defaults int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM document_layout_defaults WHERE tenant_id = ?`, tenantID).Scan(&defaults).Error)
	assert.Equal(t, 3, defaults)
	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 274))
}
