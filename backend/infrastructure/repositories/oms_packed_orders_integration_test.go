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
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	appRepo := repositories.NewSalesOrderRepo(appDB)
	_, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	_, otherWarehouseID := seedProductSKUWarehouse(t, db, otherCtx)
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }

	sessionOf := map[string]string{}
	pack := func(ctx context.Context, warehouseID, number string, sessions ...omsDomain.PackingSession) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			o := omsDomain.SalesOrder{TenantID: tenant.IDFromContext(ctx), WarehouseID: warehouseID, CurrencyCode: "EUR", Number: number,
				Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: day, CreatedAt: day,
				Billing: omsDomain.Address{FirstName: "Client", LastName: number}}
			if number == "afternoon" {
				o.BookLocalDelivery(&omsDomain.LocalDelivery{Date: day.AddDate(0, 0, 2)})
			}
			if err := repositories.NewSalesOrderRepo(db).Create(ctx, &o); err != nil {
				return err
			}
			for _, s := range sessions {
				s.TenantID, s.SalesOrderID = tenant.IDFromContext(ctx), o.ID
				if err := repositories.NewPackingSessionRepo(db).Create(ctx, &s); err != nil {
					return err
				}
				sessionOf[number] = s.ID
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

	list := func(f omsDomain.PackedOrdersFilter, limit, offset int) ([]omsDomain.PackedOrder, int64) {
		t.Helper()
		if f.From.IsZero() {
			f.From, f.To = day, day.AddDate(0, 0, 1)
		}
		var out []omsDomain.PackedOrder
		var total int64
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
			var err error
			out, total, err = appRepo.ListPacked(ctx, f, limit, offset)
			return err
		}))
		return out, total
	}
	numbers := func(ps []omsDomain.PackedOrder) []string {
		out := []string{}
		for _, p := range ps {
			out = append(out, p.Order.Number)
		}
		return out
	}

	packed, total := list(omsDomain.PackedOrdersFilter{}, 10, 0)

	require.Len(t, packed, 3)
	assert.Equal(t, int64(3), total)
	got := []string{}
	for _, p := range packed {
		got = append(got, p.Order.Number+"/"+p.PackedBy)
	}
	assert.Equal(t, []string{"afternoon/bo", "repacked/carl", "morning/ana"}, got)
	assert.True(t, at(15).Equal(packed[0].PackedAt))
	assert.Equal(t, sessionOf["afternoon"], packed[0].SessionID)
	assert.Equal(t, sessionOf["repacked"], packed[1].SessionID, "the latest finished session")

	page, _ := list(omsDomain.PackedOrdersFilter{}, 1, 1)
	assert.Equal(t, []string{"repacked"}, numbers(page))

	twoDays, _ := list(omsDomain.PackedOrdersFilter{From: day.AddDate(0, 0, -1), To: day.AddDate(0, 0, 1)}, 10, 0)
	assert.Equal(t, []string{"afternoon", "repacked", "morning", "yesterday"}, numbers(twoDays), "a range spans days")

	frozen, _ := list(omsDomain.PackedOrdersFilter{Frozen: &omsDomain.FrozenFilter{Has: true}}, 10, 0)
	assert.Equal(t, []string{"afternoon"}, numbers(frozen))
	regular, _ := list(omsDomain.PackedOrdersFilter{Frozen: &omsDomain.FrozenFilter{Has: false}}, 10, 0)
	assert.Equal(t, []string{"repacked", "morning"}, numbers(regular))

	byNumber, n := list(omsDomain.PackedOrdersFilter{Search: "MORN"}, 10, 0)
	assert.Equal(t, []string{"morning"}, numbers(byNumber))
	assert.Equal(t, int64(1), n, "the count follows the search")
	byName, _ := list(omsDomain.PackedOrdersFilter{Search: "client rep"}, 10, 0)
	assert.Equal(t, []string{"repacked"}, numbers(byName))
}
