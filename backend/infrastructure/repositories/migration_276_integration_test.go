//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 276 gives workflows a number format, keeps today's counters as
// the standard format's series, and keeps an issued invoice's payment
// text. Down goes back to one series a year.
func TestMigration276_Integration_numberSeries(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tenantID, _ := newTestTenant()

	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 275))

	exec := func(q string, args ...any) { require.NoError(t, db.Exec(q, args...).Error, q) }
	bypass := func() { exec(`SELECT set_config('app.current_tenant', 'bypass_rls', false)`) }
	bypass()
	exec(`INSERT INTO invoice_number_counters (tenant_id, year, last) VALUES (?, 2025, 80), (?, 2026, 7)`, tenantID, tenantID)
	exec(`INSERT INTO invoice_workflows (tenant_id, name, payment_term_days, is_default) VALUES (?, 'Standard', 14, TRUE)`, tenantID)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 276))
	bypass()

	var counters []struct {
		Series string
		Year   int
		Last   int
	}
	require.NoError(t, db.Raw(`SELECT series, year, last FROM invoice_number_counters WHERE tenant_id = ? ORDER BY year`, tenantID).Scan(&counters).Error)
	require.Len(t, counters, 2)
	assert.Equal(t, "{year}-{number:4}", counters[1].Series, "today's counters go on as the standard format's series")
	assert.Equal(t, 7, counters[1].Last)

	var format string
	require.NoError(t, db.Raw(`SELECT number_format FROM invoice_workflows WHERE tenant_id = ?`, tenantID).Scan(&format).Error)
	assert.Equal(t, "{year}-{number:4}", format)

	exec(`INSERT INTO invoice_number_counters (tenant_id, series, year, last) VALUES (?, 'T{number}', 0, 3), (?, '{year}-{number:4}', 2027, 1)`, tenantID, tenantID)
	exec(`INSERT INTO invoices (tenant_id, status, currency, language, bill_to_name) VALUES (?, 'draft', 'EUR', 'en', 'Jan Voorbeeld')`, tenantID)
	err = db.Exec(`UPDATE invoices SET payment_text = 'Pay' WHERE tenant_id = ?`, tenantID).Error
	assert.Error(t, err, "a draft keeps no payment text")

	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 275))
	bypass()
	var years []int
	require.NoError(t, db.Raw(`SELECT year FROM invoice_number_counters WHERE tenant_id = ? ORDER BY year`, tenantID).Pluck("year", &years).Error)
	assert.Equal(t, []int{2025, 2026, 2027}, years, "only the standard series is kept")
	require.NoError(t, goose.Up(sqlDB, migrationsDir))
}
