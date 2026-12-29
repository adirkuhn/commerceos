//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #341: a product's stock against its low line, and its last standing.
func TestProductStockAlertRepo_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	repo := repositories.NewProductStockAlertRepo()
	movements := repositories.NewStockMovementRepo(db)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, movements.Create(ctx, &invDomain.StockMovement{TenantID: tenant.IDFromContext(ctx), SKUID: skuID, WarehouseID: warehouseID,
			Type: invDomain.MovementTypeReceipt, QuantityDelta: 7, OccurredAt: time.Now(), CreatedAt: time.Now()}))
		s, err := repo.StockOfSKU(ctx, skuID)
		require.NoError(t, err)
		require.NotNil(t, s)
		assert.Equal(t, int64(7), s.Total)
		assert.Equal(t, int64(10), s.Threshold, "the shop's default line")
		assert.Equal(t, "ITEST-SKU-1", s.SKUCode)
		assert.Equal(t, "Integration Test Product", s.Name)
		assert.False(t, s.Archived)

		missing, err := repo.StockOfSKU(ctx, "00000000-0000-0000-0000-000000000000")
		require.NoError(t, err)
		assert.Nil(t, missing)

		_, recorded, err := repo.Swap(ctx, s.ProductID, pmsDomain.StockLow)
		require.NoError(t, err)
		assert.False(t, recorded, "never recorded before")
		before, recorded, err := repo.Swap(ctx, s.ProductID, pmsDomain.StockOut)
		require.NoError(t, err)
		assert.True(t, recorded)
		assert.Equal(t, pmsDomain.StockLow, before)
		before, _, err = repo.Swap(ctx, s.ProductID, pmsDomain.StockNormal)
		require.NoError(t, err)
		assert.Equal(t, pmsDomain.StockOut, before)
		return nil
	}))
}
