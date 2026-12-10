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

// TestSalesOrderRepo_Integration_ListPacked proves the Packed tab's list:
// orders whose latest finished packing falls in the window, most recently
// packed first, with who packed them; open sessions and other tenants'
// orders stay out. Read as the RLS-bound app role.
func TestSalesOrderRepo_Integration_ListPacked(t *testing.T) {
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	appRepo := repositories.NewSalesOrderRepo(appDB)
	_, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	_, otherWarehouseID := seedProductSKUWarehouse(t, db, otherCtx)
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }

	pack := func(ctx context.Context, warehouseID, number string, sessions ...omsDomain.PackingSession) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			o := omsDomain.SalesOrder{TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR", Number: number,
				Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: day, CreatedAt: day}
			if err := repositories.NewSalesOrderRepo(db).Create(ctx, &o); err != nil {
				return err
			}
			for _, s := range sessions {
				s.TenantID, s.SalesOrderID = tenant.IDFromContext(ctx), o.ID
				if err := repositories.NewPackingSessionRepo(db).Create(ctx, &s); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	done := func(when time.Time, by string) omsDomain.PackingSession {
		return omsDomain.PackingSession{Status: omsDomain.PackingSessionStatusCompleted, StartedAt: when.Add(-time.Minute), CompletedAt: &when, CompletedBy: by}
	}
	open := omsDomain.PackingSession{Status: omsDomain.PackingSessionStatusInProgress, StartedAt: at(9)}

	pack(ctx, warehouseID, "morning", done(at(9), "ana"))
	pack(ctx, warehouseID, "afternoon", done(at(15), "bo"))
	pack(ctx, warehouseID, "repacked", done(at(-20), "ana"), done(at(12), "carl"))
	pack(ctx, warehouseID, "yesterday", done(at(-2), "ana"))
	pack(ctx, warehouseID, "packing", open)
	pack(otherCtx, otherWarehouseID, "other-tenant", done(at(10), "eve"))

	var packed []omsDomain.PackedOrder
	var total int64
	require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
		var err error
		packed, total, err = appRepo.ListPacked(ctx, day, day.AddDate(0, 0, 1), 10, 0)
		return err
	}))

	require.Len(t, packed, 3)
	assert.Equal(t, int64(3), total)
	got := []string{}
	for _, p := range packed {
		got = append(got, p.Order.Number+"/"+p.PackedBy)
	}
	assert.Equal(t, []string{"afternoon/bo", "repacked/carl", "morning/ana"}, got)
	assert.True(t, at(15).Equal(packed[0].PackedAt))

	var page []omsDomain.PackedOrder
	require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
		var err error
		page, _, err = appRepo.ListPacked(ctx, day, day.AddDate(0, 0, 1), 1, 1)
		return err
	}))
	require.Len(t, page, 1)
	assert.Equal(t, "repacked", page[0].Order.Number)
}
