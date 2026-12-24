//go:build integration

package repositories_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The #293 migrations add the part of a line's unit price below the cent:
// lines written before it, or by the previous release, get 0; it stays
// between -50 and 50; going down drops it and keeps the lines.
func TestMigrationIncomingUnitPriceFraction_Integration(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	tid, _ := newTestTenant()
	mig := newMigrator(t, dsn)
	mig.DownTo(20261224095959)

	var doc string
	require.NoError(t, db.Raw(`INSERT INTO incoming_documents (tenant_id, kind, currency) VALUES (?, 'receipt', 'EUR') RETURNING id`, tid).Row().Scan(&doc))
	line := func(cols, vals string) error {
		return db.Exec(`INSERT INTO incoming_document_lines (tenant_id, document_id, position, quantity_milli, unit_price_minor`+cols+`)
			VALUES (?, ?, 0, 40250, 188`+vals+`)`, tid, doc).Error
	}
	require.NoError(t, line("", ""), "a line of the previous release")
	assert.Error(t, line(", unit_price_fraction_e4", ", -10"), "no fraction before the migration")

	mig.Up()
	var fractions []int
	require.NoError(t, db.Raw(`SELECT unit_price_fraction_e4 FROM incoming_document_lines WHERE document_id = ?`, doc).Scan(&fractions).Error)
	assert.Equal(t, []int{0}, fractions, "an existing line keeps its price")
	assert.NoError(t, line("", ""), "the previous release still inserts lines")
	assert.NoError(t, line(", unit_price_fraction_e4", ", -10"))
	assert.NoError(t, line(", unit_price_fraction_e4", ", 50"))
	assert.Error(t, line(", unit_price_fraction_e4", ", 51"))
	assert.Error(t, line(", unit_price_fraction_e4", ", -51"))

	mig.DownTo(20261224095959)
	var n int
	require.NoError(t, db.Raw(`SELECT count(*) FROM incoming_document_lines WHERE document_id = ?`, doc).Row().Scan(&n))
	assert.Equal(t, 4, n)
	assert.Error(t, line(", unit_price_fraction_e4", ", 0"), "the column is gone")
}
