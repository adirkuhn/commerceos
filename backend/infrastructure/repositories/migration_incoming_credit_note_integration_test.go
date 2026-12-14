//go:build integration

package repositories_test

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 20261214150000 lets an incoming document be a credit note,
// held to a purchase invoice's supplier and reference once booked, with
// the number of the invoice it corrects; down takes it back.
func TestMigrationIncomingCreditNote_Integration(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	insert := func(cols, vals string) error {
		return db.Exec(`INSERT INTO incoming_documents (tenant_id, currency, `+cols+`) VALUES (?, 'EUR', `+vals+`)`, tid).Error
	}
	assert.NoError(t, insert("kind, corrects_reference", "'credit_note', 'FAC FRA1/4685'"))
	assert.Error(t, insert("kind, status, document_date", "'credit_note', 'booked', '2026-12-01'"), "a booked credit note names its supplier and reference")
	assert.Error(t, insert("kind, status, document_date", "'purchase_invoice', 'booked', '2026-12-01'"), "a purchase invoice still does")
	assert.NoError(t, insert("kind, status, document_date", "'receipt', 'booked', '2026-12-01'"))
	assert.Error(t, insert("kind, corrects_reference", "'purchase_invoice', 'FAC 1'"), "only a credit note corrects an invoice")

	require.NoError(t, db.Exec(`DELETE FROM incoming_documents WHERE kind = 'credit_note'`).Error)
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 20261214120000, goose.WithAllowMissing()))
	assert.Error(t, insert("kind", "'credit_note'"))
	assert.Error(t, insert("kind, status, document_date", "'purchase_invoice', 'booked', '2026-12-01'"))

	require.NoError(t, goose.Up(sqlDB, migrationsDir, goose.WithAllowMissing()))
	assert.NoError(t, insert("kind", "'credit_note'"))
}
