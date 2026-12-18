//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func seedOrderWithMethod(t *testing.T, db *gorm.DB, ctx context.Context, warehouseID, method, title string, at time.Time) {
	t.Helper()
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		order := omsDomain.SalesOrder{
			TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR", Status: omsDomain.SalesOrderStatusProcessing,
			ShippingMethod: method, ShippingMethodTitle: title, OccurredAt: at, CreatedAt: at, UpdatedAt: at,
		}
		return repositories.NewSalesOrderRepo(db).Create(ctx, &order)
	})
	require.NoError(t, err)
}

func usedShippingMethods(t *testing.T, db *gorm.DB, ctx context.Context) []omsDomain.UsedShippingMethod {
	t.Helper()
	var out []omsDomain.UsedShippingMethod
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		out, err = repositories.NewSalesOrderRepo(db).UsedShippingMethods(ctx)
		return err
	})
	require.NoError(t, err)
	return out
}

func TestSalesOrderRepo_Integration_UsedShippingMethods(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	_, ctx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	seedOrderWithMethod(t, db, ctx, warehouseID, "cb_frozen_delivery", "Frozen delivery", day)
	seedOrderWithMethod(t, db, ctx, warehouseID, "cb_frozen_delivery", "Entrega de congelados", day.AddDate(0, 0, 2))
	seedOrderWithMethod(t, db, ctx, warehouseID, "flat_rate", "PostNL", day.AddDate(0, 0, 1))
	seedOrderWithMethod(t, db, ctx, warehouseID, "", "", day)

	_, otherCtx := newTestTenant()
	_, otherWarehouse := seedProductSKUWarehouse(t, db, otherCtx)
	seedOrderWithMethod(t, db, otherCtx, otherWarehouse, "other_shop_method", "Not ours", day)

	// Read as the app role, so RLS keeps the other shop's method out.
	got := usedShippingMethods(t, newAppRoleDB(t, dsn), ctx)

	require.Len(t, got, 2)
	assert.Equal(t, omsDomain.UsedShippingMethod{Method: "cb_frozen_delivery", Title: "Entrega de congelados", Orders: 2, LastUsedAt: day.AddDate(0, 0, 2)}, got[0])
	assert.Equal(t, "flat_rate", got[1].Method)
	assert.Equal(t, 1, got[1].Orders)
}
