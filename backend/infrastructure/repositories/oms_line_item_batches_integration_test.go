//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestSalesOrderLineItemStockMovementRepo_Integration_BatchesByLineItems:
// a line's batches are the net of its linked movements per batch (a
// restock that put some back is subtracted, a batch put back in full is
// gone), soonest expiry first; stock from the general ledger has no batch
// and is left out, and so is a line nothing was taken for.
func TestSalesOrderLineItemStockMovementRepo_Integration_BatchesByLineItems(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	linkRepo := repositories.NewSalesOrderLineItemStockMovementRepo(db)

	early := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	late := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	var split, single, untaken, earlyID, lateID string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		tid := tenant.IDFromContext(ctx)
		order := omsDomain.SalesOrder{TenantID: tid, WarehouseID: warehouseID, CurrencyCode: "EUR", OccurredAt: now, CreatedAt: now}
		if err := repositories.NewSalesOrderRepo(db).Create(ctx, &order); err != nil {
			return err
		}
		lines := repositories.NewSalesOrderLineItemRepo(db)
		line := func() string {
			li := omsDomain.SalesOrderLineItem{TenantID: tid, SalesOrderID: order.ID, SKUID: &skuID, Quantity: 5, PriceMinorUnits: 100, CreatedAt: now}
			require.NoError(t, lines.Create(ctx, &li))
			return li.ID
		}
		split, single, untaken = line(), line(), line()

		batches := repositories.NewBatchRepo(db)
		batch := func(lot string, expiry *time.Time) string {
			b := invDomain.Batch{TenantID: tid, SKUID: skuID, WarehouseID: warehouseID, LotNumber: lot, ExpiryDate: expiry, ReceivedAt: now, CreatedAt: now, UpdatedAt: now}
			require.NoError(t, batches.Create(ctx, &b))
			return b.ID
		}
		lateID, earlyID = batch("L-LATE", &late), batch("L-EARLY", &early)
		goneID := batch("L-GONE", &early)

		movements := repositories.NewStockMovementRepo(db)
		link := func(lineID string, batchID *string, delta int64) {
			m := invDomain.StockMovement{TenantID: tid, SKUID: skuID, WarehouseID: warehouseID, BatchID: batchID, Type: invDomain.MovementTypeSale, QuantityDelta: delta, OccurredAt: now, CreatedAt: now}
			require.NoError(t, movements.Create(ctx, &m))
			require.NoError(t, linkRepo.Create(ctx, &omsDomain.SalesOrderLineItemStockMovement{
				TenantID: tid, SalesOrderLineItemID: lineID, StockMovementID: m.ID, BatchID: batchID, QuantityDelta: delta, CreatedAt: now,
			}))
		}
		// The split line: 3 from the late batch, 2 from the early one, 1 from
		// the general stock; then 1 of the late batch put back.
		link(split, &lateID, -3)
		link(split, &earlyID, -2)
		link(split, nil, -1)
		link(split, &lateID, 1)
		// The single line: all 5 from the early batch; a batch taken and put back in full.
		link(single, &earlyID, -5)
		link(single, &goneID, -2)
		link(single, &goneID, 2)
		return nil
	}))

	var got map[string][]omsDomain.LineItemBatch
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		got, err = linkRepo.BatchesByLineItems(ctx, []string{split, single, untaken})
		return err
	}))

	require.Len(t, got, 2, "the line nothing was taken for is absent")
	require.Len(t, got[split], 2)
	assert.Equal(t, "L-EARLY", got[split][0].LotNumber, "soonest expiry first")
	assert.Equal(t, earlyID, got[split][0].BatchID)
	assert.Equal(t, int64(2), got[split][0].Quantity)
	require.NotNil(t, got[split][0].ExpiryDate)
	assert.Equal(t, "2027-01-05", got[split][0].ExpiryDate.Format("2006-01-02"))
	assert.Equal(t, "L-LATE", got[split][1].LotNumber)
	assert.Equal(t, int64(2), got[split][1].Quantity, "3 taken, 1 put back")
	require.Len(t, got[single], 1, "a batch put back in full is gone")
	assert.Equal(t, int64(5), got[single][0].Quantity)
	assert.Equal(t, single, got[single][0].LineItemID)
}

// TestSalesOrderLineItemStockMovementRepo_Integration_BatchesByLineItemsNoIDs asks nothing for no lines.
func TestSalesOrderLineItemStockMovementRepo_Integration_BatchesByLineItemsNoIDs(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		got, err := repositories.NewSalesOrderLineItemStockMovementRepo(db).BatchesByLineItems(ctx, nil)
		assert.Empty(t, got)
		return err
	}))
}
