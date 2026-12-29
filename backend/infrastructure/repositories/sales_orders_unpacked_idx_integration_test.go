//go:build integration

package repositories_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The picking and packing queues filter on packed = false; the partial
// index keeps them off a scan of every order a shop ever had. Down drops
// it, up builds it again.
func TestSalesOrdersUnpackedIndex_Integration(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	mig := newMigrator(t, dsn)
	def := func() string {
		var d string
		require.NoError(t, db.Raw(`SELECT coalesce((SELECT indexdef FROM pg_indexes
			WHERE tablename = 'sales_orders' AND indexname = 'sales_orders_unpacked_idx'), '')`).Scan(&d).Error)
		return d
	}
	assert.Contains(t, def(), "(tenant_id, status) WHERE (packed = false)")

	mig.DownTo(20261231999000)
	assert.Empty(t, def())
	mig.Up()
	assert.Contains(t, def(), "WHERE (packed = false)")
}
