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

// #393: the picking and packing queues run oldest order first, the one
// that waited longest; equal times always come in the same order, so a
// page never repeats an order nor misses one. Read as the RLS-bound app
// role.
func TestSalesOrderRepo_Integration_QueuesRunOldestFirst(t *testing.T) {
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	appRepo := repositories.NewSalesOrderRepo(appDB)
	_, ctx := newTestTenant()
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tid := tenant.IDFromContext(ctx)
		w := &invDomain.Warehouse{TenantID: tid, Name: "W", Active: true, CreatedAt: base, UpdatedAt: base}
		if err := repositories.NewWarehouseRepo(db).Create(ctx, w); err != nil {
			return err
		}
		for number, at := range map[string]time.Time{
			"Q-newest": base.Add(72 * time.Hour), "Q-oldest": base, "Q-middle": base.Add(24 * time.Hour),
			"Q-same-1": base.Add(48 * time.Hour), "Q-same-2": base.Add(48 * time.Hour), "Q-same-3": base.Add(48 * time.Hour),
		} {
			o := omsDomain.SalesOrder{TenantID: tid, WarehouseID: w.ID, CurrencyCode: "EUR", Number: number,
				Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: at, CreatedAt: base}
			if err := repositories.NewSalesOrderRepo(db).Create(ctx, &o); err != nil {
				return err
			}
		}
		return nil
	}))

	list := func(f omsDomain.ListSalesOrdersFilter) []string {
		t.Helper()
		var out []string
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
			orders, _, err := appRepo.List(ctx, f)
			for _, o := range orders {
				out = append(out, o.Number)
			}
			return err
		}))
		return out
	}
	queue := func(view omsDomain.QueueView, picking bool) omsDomain.ListSalesOrdersFilter {
		f := omsDomain.ListSalesOrdersFilter{AwaitingPacking: !picking, AwaitingPicking: picking}
		view.Narrow(&f, nil)
		return f
	}

	for _, picking := range []bool{false, true} {
		for _, view := range []omsDomain.QueueView{omsDomain.QueueViewRegular, omsDomain.QueueViewAll} {
			got := list(queue(view, picking))
			require.Len(t, got, 6, "%s picking=%v", view, picking)
			assert.Equal(t, []string{"Q-oldest", "Q-middle"}, got[:2], "%s picking=%v", view, picking)
			assert.Equal(t, "Q-newest", got[5], "%s picking=%v", view, picking)
		}
	}

	all := list(queue(omsDomain.QueueViewAll, false))
	var paged []string
	for offset := 0; offset < 6; offset += 2 {
		f := queue(omsDomain.QueueViewAll, false)
		f.Limit, f.Offset = 2, offset
		paged = append(paged, list(f)...)
	}
	assert.Equal(t, all, paged, "pages of 2 add up to the whole queue: none twice, none missing")
	assert.Equal(t, all, list(queue(omsDomain.QueueViewAll, false)), "the same order every time")

	search := queue(omsDomain.QueueViewAll, true)
	search.Search = "Q-"
	assert.Equal(t, all, list(search), "a search keeps the order")

	sales := list(omsDomain.ListSalesOrdersFilter{})
	assert.Equal(t, "Q-newest", sales[0], "the sales orders list stays newest first")
}
