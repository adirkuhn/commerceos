//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestDiscardRecordRepo_Integration_DiscardPhoto(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	movementRepo := repositories.NewStockMovementRepo(db)
	discardRepo := repositories.NewDiscardRecordRepo(db)
	photo := "private:" + tenant.IDFromContext(ctx) + "/p.jpg"

	var withPhoto, without invDomain.DiscardRecord
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		movement := invDomain.StockMovement{
			TenantID: tenant.IDFromContext(ctx), SKUID: skuID, WarehouseID: warehouseID,
			Type: invDomain.MovementTypeLost, QuantityDelta: -2, OccurredAt: now, CreatedAt: now,
		}
		if err := movementRepo.Create(ctx, &movement); err != nil {
			return err
		}
		withPhoto = invDomain.DiscardRecord{TenantID: tenant.IDFromContext(ctx), SKUID: skuID, WarehouseID: warehouseID,
			MovementID: movement.ID, Type: invDomain.MovementTypeLost, Quantity: 1, PhotoURL: &photo, DiscardedAt: now, CreatedAt: now}
		if err := discardRepo.Create(ctx, &withPhoto); err != nil {
			return err
		}
		without = invDomain.DiscardRecord{TenantID: tenant.IDFromContext(ctx), SKUID: skuID, WarehouseID: warehouseID,
			MovementID: movement.ID, Type: invDomain.MovementTypeLost, Quantity: 1, DiscardedAt: now, CreatedAt: now}
		return discardRepo.Create(ctx, &without)
	})
	require.NoError(t, err)

	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		got, err := discardRepo.DiscardPhoto(ctx, withPhoto.ID)
		require.NoError(t, err)
		assert.Equal(t, photo, got)

		_, err = discardRepo.DiscardPhoto(ctx, without.ID)
		assert.ErrorIs(t, err, invDomain.ErrDiscardPhotoNotFound)
		_, err = discardRepo.DiscardPhoto(ctx, "00000000-0000-4000-8000-000000000000")
		assert.ErrorIs(t, err, invDomain.ErrDiscardPhotoNotFound)
		return nil
	})
	require.NoError(t, err)
}
