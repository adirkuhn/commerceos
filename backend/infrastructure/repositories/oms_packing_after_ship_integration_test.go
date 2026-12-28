//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// #337: an order the carrier scanned while its packing was still open with
// changes waiting stays in the packing queue, to be finished; one whose
// open packing holds only packs, or whose packing was finished, does not.
func TestSalesOrderRepo_Integration_PackingQueueKeepsShippedOrdersWithChangesWaiting(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	orders := repositories.NewSalesOrderRepo(db)
	sessions := repositories.NewPackingSessionRepo(db)
	scans := repositories.NewPackScanRepo(db)

	var shippedID, completedID string
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		specs := []struct {
			extID   string
			status  omsDomain.SalesOrderStatus
			session omsDomain.PackingSessionStatus // "" means none
			actions []omsDomain.PackScanActionType
			id      *string
		}{
			{"pas-shipped-refund", omsDomain.SalesOrderStatusShipped, omsDomain.PackingSessionStatusInProgress, []omsDomain.PackScanActionType{omsDomain.PackScanActionPack, omsDomain.PackScanActionRefund}, &shippedID},
			{"pas-completed-new-item", omsDomain.SalesOrderStatusCompleted, omsDomain.PackingSessionStatusInProgress, []omsDomain.PackScanActionType{omsDomain.PackScanActionNewItem}, &completedID},
			{"pas-shipped-packs-only", omsDomain.SalesOrderStatusShipped, omsDomain.PackingSessionStatusInProgress, []omsDomain.PackScanActionType{omsDomain.PackScanActionPack}, nil},
			{"pas-shipped-finished", omsDomain.SalesOrderStatusShipped, omsDomain.PackingSessionStatusCompleted, []omsDomain.PackScanActionType{omsDomain.PackScanActionRefund}, nil},
			{"pas-shipped-no-session", omsDomain.SalesOrderStatusShipped, "", nil, nil},
			{"pas-cancelled-refund", omsDomain.SalesOrderStatusCancelled, omsDomain.PackingSessionStatusInProgress, []omsDomain.PackScanActionType{omsDomain.PackScanActionRefund}, nil},
		}
		for _, s := range specs {
			order := omsDomain.SalesOrder{
				TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR",
				Status: s.status, Fulfilled: true, OccurredAt: now, CreatedAt: now,
			}
			if err := orders.Create(ctx, &order); err != nil {
				return err
			}
			setOrigin(t, ctx, order.ID, integrationsDomain.Origin(omsDomain.SalesOrderSourceWooCommerce), nil, s.extID)
			if s.id != nil {
				*s.id = order.ID
			}
			if s.session == "" {
				continue
			}
			session := omsDomain.PackingSession{TenantID: tenant.IDFromContext(ctx), SalesOrderID: order.ID, Status: s.session, StartedAt: now}
			if err := sessions.Create(ctx, &session); err != nil {
				return err
			}
			for _, a := range s.actions {
				scan := omsDomain.PackScan{TenantID: tenant.IDFromContext(ctx), SessionID: session.ID, SKUID: skuID, ActionType: a, Quantity: 1, ScannedAt: now, ScannedBy: "user-1"}
				if err := scans.Create(ctx, &scan); err != nil {
					return err
				}
			}
		}
		return nil
	})
	require.NoError(t, err)

	var queue []omsDomain.SalesOrder
	var total int64
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		queue, total, err = orders.List(ctx, omsDomain.ListSalesOrdersFilter{Limit: 50, AwaitingPacking: true})
		return err
	})
	require.NoError(t, err)
	ids := make([]string, len(queue))
	for i, o := range queue {
		ids[i] = o.ID
	}
	assert.ElementsMatch(t, []string{shippedID, completedID}, ids)
	assert.Equal(t, int64(2), total)
}
