//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 263 folds tax classes into VAT codes: each class becomes the
// active sales code at its rate in the shop's tax country (a new code when
// there is none), products and channel links follow, and the default
// class's code becomes the default.
func TestMigration263_Integration_foldsTaxClassesIntoVATCodes(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tenantID, ctx := newTestTenant()
	skuID, _ := seedProductSKUWarehouse(t, db, ctx)

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 262))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	exec(`INSERT INTO tenant_settings (tenant_id, default_tax_country) VALUES (?, 'NL')`, tenantID)
	exec(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, position) VALUES
		(?, 'sales_high', '21% VAT', 'sales', 2100, 0), (?, 'sales_low', '9% VAT', 'sales', 900, 1), (?, 'purchase_low', '9% in', 'purchase', 900, 2)`,
		tenantID, tenantID, tenantID)
	var low, special string
	require.NoError(t, db.Raw(`INSERT INTO tax_classes (tenant_id, name, is_default) VALUES (?, 'LOW', true) RETURNING id`, tenantID).Scan(&low).Error)
	require.NoError(t, db.Raw(`INSERT INTO tax_classes (tenant_id, name) VALUES (?, 'Special') RETURNING id`, tenantID).Scan(&special).Error)
	exec(`INSERT INTO tax_rates (tenant_id, tax_class_id, country, rate_basis_points) VALUES (?, ?, 'BE', 600), (?, ?, 'NL', 900), (?, ?, 'NL', 600)`,
		tenantID, low, tenantID, low, tenantID, special)
	exec(`UPDATE skus SET tax_class_id = ? WHERE id = ?`, special, skuID)
	exec(`INSERT INTO external_tax_class_links (tenant_id, provider, external_slug, tax_class_id) VALUES (?, 'woocommerce', 'reduced-rate', ?)`, tenantID, low)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 263))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	codeOf := func(key string) string {
		var id string
		require.NoError(t, db.Raw(`SELECT id FROM vat_codes WHERE tenant_id = ? AND key = ?`, tenantID, key).Scan(&id).Error)
		return id
	}
	var linked string
	require.NoError(t, db.Raw(`SELECT vat_code_id FROM external_tax_class_links WHERE tenant_id = ?`, tenantID).Scan(&linked).Error)
	assert.Equal(t, codeOf("sales_low"), linked, "LOW is 9% in NL: the sales code at 9%")

	var def string
	require.NoError(t, db.Raw(`SELECT id FROM vat_codes WHERE tenant_id = ? AND is_default`, tenantID).Scan(&def).Error)
	assert.Equal(t, codeOf("sales_low"), def, "the default class's code is the default")

	var sku struct {
		VATCodeID string
		Name      string
		Rate      int
	}
	require.NoError(t, db.Raw(`SELECT s.vat_code_id, v.name, v.rate_basis_points AS rate FROM skus s JOIN vat_codes v ON v.id = s.vat_code_id WHERE s.id = ?`, skuID).Scan(&sku).Error)
	assert.Equal(t, "Special", sku.Name, "no code at 6%: one is added, named after the class")
	assert.Equal(t, 600, sku.Rate)

	var tables int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_name IN ('tax_classes', 'tax_rates')`).Scan(&tables).Error)
	assert.Zero(t, tables)
}
