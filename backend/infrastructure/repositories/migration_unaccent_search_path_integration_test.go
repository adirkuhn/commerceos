//go:build integration

package repositories_test

import (
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Autovacuum's analyze runs with an empty search_path. immutable_unaccent()
// sits in the trigram indexes on products, customers, suppliers and orders,
// so it must resolve unaccent and its dictionary without one, or those
// tables are never analysed.
func TestImmutableUnaccent_Integration_worksWithEmptySearchPath(t *testing.T) {
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	seedProductSKUWarehouse(t, db, ctx) // ANALYZE only evaluates index expressions over rows

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec(`SET LOCAL search_path = ''`).Error)

		var out string
		require.NoError(t, tx.Raw(`SELECT public.immutable_unaccent('Açaí Feijão')`).Scan(&out).Error)
		assert.Equal(t, "Acai Feijao", out)

		for _, table := range []string{"public.products", "public.customers", "public.suppliers", "public.sales_orders"} {
			require.NoError(t, tx.Exec(`ANALYZE `+table).Error, table)
		}
		return nil
	}))
}

// Qualifying the names must keep the function inlinable, so searches on
// immutable_unaccent(name) still use the trigram index.
func TestImmutableUnaccent_Integration_searchStillUsesTrigramIndex(t *testing.T) {
	db := newIntegrationDB(t)

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec(`SET LOCAL enable_seqscan = off`).Error)
		var rows []string
		require.NoError(t, tx.Raw(`EXPLAIN SELECT id FROM products WHERE immutable_unaccent(name) ILIKE immutable_unaccent('%acai%')`).Scan(&rows).Error)
		assert.Contains(t, strings.Join(rows, "\n"), "idx_products_name_trgm")
		return nil
	}))
}

// The down step puts back the old body, and up again re-applies the fix.
func TestImmutableUnaccent_Integration_downAndUpAgain(t *testing.T) {
	db, dsn := newIntegrationDBAndDSN(t)
	sqlDB, err := goose.OpenDBWithDriver("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	body := func() string {
		var src string
		require.NoError(t, db.Raw(`SELECT prosrc FROM pg_proc WHERE oid = 'public.immutable_unaccent(text)'::regprocedure`).Scan(&src).Error)
		return src
	}
	require.NoError(t, goose.DownTo(sqlDB, migrationsDir, 20261218213000))
	assert.Contains(t, body(), "unaccent('unaccent', $1)")
	var out string
	require.NoError(t, db.Raw(`SELECT immutable_unaccent('Açaí')`).Scan(&out).Error)
	assert.Equal(t, "Acai", out)

	require.NoError(t, goose.UpTo(sqlDB, migrationsDir, 20261218230000))
	assert.Contains(t, body(), "public.unaccent('public.unaccent'::pg_catalog.regdictionary, $1)")
}
