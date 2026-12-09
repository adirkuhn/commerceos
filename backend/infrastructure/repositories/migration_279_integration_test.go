//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 279 lets every line name its category (one of the shop's
// revenue accounts) and a quote's product line take its own VAT code.
// Down drops both.
func TestMigration279_Integration_lineCategoryAndVAT(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tenantID, _ := newTestTenant()
	otherTenant, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 279))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	bypass()
	account := func(tenant, code, typ string) string {
		var id string
		require.NoError(t, db.Raw(`INSERT INTO ledger_accounts (tenant_id, code, name, type) VALUES (?, ?, ?, ?) RETURNING id`,
			tenant, code, "Account "+code, typ).Scan(&id).Error)
		return id
	}
	revenue, expense, foreign := account(tenantID, "8100", "revenue"), account(tenantID, "4000", "expenses"), account(otherTenant, "8000", "revenue")
	var vatID, quoteID, invoiceID string
	require.NoError(t, db.Raw(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, '9%', 'sales', 900) RETURNING id`, tenantID).Scan(&vatID).Error)
	require.NoError(t, db.Raw(`INSERT INTO quotes (tenant_id, reference_text, quote_date) VALUES (?, 'Catering', CURRENT_DATE) RETURNING id`, tenantID).Scan(&quoteID).Error)
	require.NoError(t, db.Raw(`INSERT INTO invoices (tenant_id, status, currency, language, bill_to_name) VALUES (?, 'draft', 'EUR', 'en', 'Jan Voorbeeld') RETURNING id`,
		tenantID).Scan(&invoiceID).Error)

	exec(`INSERT INTO quote_lines (quote_id, tenant_id, position, product_id, sku_id, quantity, unit_price_minor_units, vat_code_id, ledger_account_id)
		VALUES (?, ?, 0, gen_random_uuid(), gen_random_uuid(), 1, 100, ?, ?)`, quoteID, tenantID, vatID, revenue)
	exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, ledger_account_id)
		VALUES (?, ?, 0, 'Catering', 1000, 100, ?)`, tenantID, invoiceID, revenue)

	for name, acc := range map[string]string{"an expense account": expense, "another shop's account": foreign} {
		err := db.Exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, ledger_account_id)
			VALUES (?, ?, 1, 'x', 1000, 100, ?)`, tenantID, invoiceID, acc).Error
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "LINE_CATEGORY_NOT_REVENUE", name)
		bypass()
	}

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 278))
	bypass()
	var vatLeft int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM quote_lines WHERE quote_id = ? AND vat_code_id IS NOT NULL`, quoteID).Scan(&vatLeft).Error)
	assert.Zero(t, vatLeft, "down gives product lines their product's VAT again")
	var invoiceLines int
	require.NoError(t, db.Raw(`SELECT COUNT(*) FROM invoice_lines WHERE invoice_id = ? AND ledger_account_id = ?`, invoiceID, revenue).Scan(&invoiceLines).Error)
	assert.Equal(t, 1, invoiceLines, "an invoice line keeps its account")

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 279))
	bypass()
	exec(`DELETE FROM invoices WHERE tenant_id = ?`, tenantID)
	exec(`DELETE FROM quotes WHERE tenant_id = ?`, tenantID)
	exec(`DELETE FROM vat_codes WHERE tenant_id = ?`, tenantID)
	exec(`DELETE FROM ledger_accounts WHERE tenant_id IN (?, ?)`, tenantID, otherTenant)
}
