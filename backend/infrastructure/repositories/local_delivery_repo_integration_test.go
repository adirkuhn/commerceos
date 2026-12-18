//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestSalesOrderRepo_Integration_LocalDelivery proves a booked own delivery
// round-trips (Create, FindByID, Update clearing it) and the delivery date
// range filter: only this tenant's orders booked inside the range, read as
// the RLS-bound app role.
func TestSalesOrderRepo_Integration_LocalDelivery(t *testing.T) {
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	appRepo := repositories.NewSalesOrderRepo(appDB)
	repo := repositories.NewSalesOrderRepo(db)
	_, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	_, otherWarehouseID := seedProductSKUWarehouse(t, db, otherCtx)

	day := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		require.NoError(t, err)
		return d
	}
	confirmed := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)
	seed := func(ctx context.Context, warehouseID string, delivery *omsDomain.LocalDelivery) string {
		t.Helper()
		var id string
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			o := omsDomain.SalesOrder{
				TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR",
				Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: time.Now(), CreatedAt: time.Now(),
			}
			o.BookLocalDelivery(delivery)
			err := repo.Create(ctx, &o)
			id = o.ID
			return err
		}))
		return id
	}
	booked := seed(ctx, warehouseID, &omsDomain.LocalDelivery{
		Date: day("2026-12-12"), Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}, PresenceConfirmedAt: &confirmed,
	})
	nextWeek := seed(ctx, warehouseID, &omsDomain.LocalDelivery{Date: day("2026-12-19")})
	seed(ctx, warehouseID, nil)
	seed(otherCtx, otherWarehouseID, &omsDomain.LocalDelivery{Date: day("2026-12-12")})

	from, to := day("2026-12-12"), day("2026-12-12")
	var stored *omsDomain.SalesOrder
	var listed []omsDomain.SalesOrder
	var count int64
	require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
		var err error
		if stored, err = appRepo.FindByID(ctx, booked); err != nil {
			return err
		}
		filter := omsDomain.ListSalesOrdersFilter{DeliveryFrom: &from, DeliveryTo: &to}
		if listed, _, err = appRepo.List(ctx, filter); err != nil {
			return err
		}
		count, err = appRepo.Count(ctx, filter)
		return err
	}))

	require.NotNil(t, stored.LocalDelivery, "the delivery must round-trip")
	assert.Equal(t, day("2026-12-12"), stored.LocalDelivery.Date)
	assert.Equal(t, omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}, stored.LocalDelivery.Slot)
	require.NotNil(t, stored.LocalDelivery.PresenceConfirmedAt)
	assert.True(t, confirmed.Equal(*stored.LocalDelivery.PresenceConfirmedAt))
	require.NotNil(t, stored.ShipByDate)
	assert.Equal(t, "2026-12-12", stored.ShipByDate.Format(time.DateOnly))

	require.Len(t, listed, 1, "only this tenant's order booked on the 12th")
	assert.Equal(t, booked, listed[0].ID)
	assert.Equal(t, int64(1), count)

	weekFrom, weekTo := day("2026-12-12"), day("2026-12-19")
	require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
		var err error
		listed, _, err = appRepo.List(ctx, omsDomain.ListSalesOrdersFilter{DeliveryFrom: &weekFrom, DeliveryTo: &weekTo})
		return err
	}))
	ids := []string{}
	for _, o := range listed {
		ids = append(ids, o.ID)
	}
	assert.ElementsMatch(t, []string{booked, nextWeek}, ids, "the range is inclusive on both ends")

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		if err := repo.Update(ctx, nextWeek, map[string]any{"delivery_date": nil, "delivery_slot_start": "", "delivery_slot_end": "", "delivery_presence_confirmed_at": nil}); err != nil {
			return err
		}
		var err error
		stored, err = repo.FindByID(ctx, nextWeek)
		return err
	}))
	assert.Nil(t, stored.LocalDelivery, "a cleared delivery reads back as none")
}
