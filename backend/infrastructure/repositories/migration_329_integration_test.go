//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 329 gives the sales codes of an RGS chart the turnover
// account of their box and has the invoices with lines at them posted
// again; other charts and codes are left alone.
func TestMigration329_Integration_revenueAccountPerVATCode(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	rgs, _ := newTestTenant()
	own, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 328))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	id := func(q string, args ...any) (out string) {
		require.NoError(t, db.Raw(q, args...).Row().Scan(&out), q)
		return out
	}
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)
	high := id(`INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy) VALUES (?, '8002010', '1a', 'revenue', 'WOmzNohOlh') RETURNING id`, rgs)
	low := id(`INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy) VALUES (?, '8002020', '1b', 'revenue', 'WOmzNohOlv') RETURNING id`, rgs)
	oss := id(`INSERT INTO ledger_accounts (tenant_id, code, name, type, taxonomy) VALUES (?, '8002100', '3c', 'revenue', 'WOmzNohOla') RETURNING id`, rgs)
	code := func(tid, key, kind, boxes string, country any) string {
		return id(`INSERT INTO vat_codes (tenant_id, key, name, kind, rate_basis_points, boxes, position, country)
			VALUES (?, ?, ?, ?, 0, ?::jsonb, 0, ?) RETURNING id`, tid, key, key, kind, boxes, country)
	}
	salesHigh := code(rgs, "sales_high", "sales", `["1a"]`, nil)
	salesLow := code(rgs, "sales_low", "sales", `["1b"]`, nil)
	salesZero := code(rgs, "sales_zero", "sales", `["1e"]`, nil)
	ossDE := code(rgs, "oss_de_standard", "sales", `[]`, "DE")
	purchase := code(rgs, "purchase_high", "purchase", `["5b"]`, nil)
	ownHigh := code(own, "sales_high", "sales", `["1a"]`, nil)

	invoice := func(tid, vatID string, category any) string {
		inv := id(`INSERT INTO invoices (tenant_id, status, currency, language, bill_to_name) VALUES (?, 'draft', 'EUR', 'en', 'Jan Voorbeeld') RETURNING id`, tid)
		exec(`INSERT INTO invoice_lines (tenant_id, invoice_id, position, description, quantity_milli, unit_price_minor, vat_code_id, ledger_account_id)
			VALUES (?, ?, 0, 'x', 1000, 100, ?, ?)`, tid, inv, vatID, category)
		exec(`INSERT INTO posting_checks (tenant_id, source_type, source_id) VALUES (?, 'sales_invoice', ?)`, tid, inv)
		return inv
	}
	onSales := invoice(rgs, salesLow, nil)
	categorised := invoice(rgs, salesLow, high)
	unmapped := invoice(rgs, salesZero, nil)
	otherShop := invoice(own, ownHigh, nil)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 329))
	exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`)

	revenue := func(codeID string) (out *string) {
		require.NoError(t, db.Raw(`SELECT revenue_account_id::text FROM vat_codes WHERE id = ?`, codeID).Row().Scan(&out))
		return out
	}
	assert.Equal(t, &high, revenue(salesHigh))
	assert.Equal(t, &low, revenue(salesLow))
	assert.Equal(t, &oss, revenue(ossDE), "an OSS code's turnover is a distance sale")
	assert.Nil(t, revenue(salesZero), "the chart has no 1e account")
	assert.Nil(t, revenue(purchase))
	assert.Nil(t, revenue(ownHigh), "a chart without RGS accounts")

	checked := func(inv string) (n int64) {
		require.NoError(t, db.Raw(`SELECT COUNT(*) FROM posting_checks WHERE source_id = ?`, inv).Scan(&n).Error)
		return n
	}
	assert.Zero(t, checked(onSales), "posts again on the 1b account")
	assert.Equal(t, int64(1), checked(categorised), "its category keeps it where it is")
	assert.Equal(t, int64(1), checked(unmapped))
	assert.Equal(t, int64(1), checked(otherShop))

	require.Error(t, db.Exec(`UPDATE vat_codes SET revenue_account_id = ? WHERE id = ?`, high, purchase).Error, "only a sales code")
	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
