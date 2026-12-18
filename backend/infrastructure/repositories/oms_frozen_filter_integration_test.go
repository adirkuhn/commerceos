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

// TestSalesOrderRepo_Integration_FrozenFilter proves the picking/packing
// queues' frozen/regular split: an order is frozen when it has a delivery
// appointment or goes by an own-delivery method (not booked yet); the
// frozen view runs by delivery date then slot, unbooked last. Read as the
// RLS-bound app role.
func TestSalesOrderRepo_Integration_FrozenFilter(t *testing.T) {
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	appRepo := repositories.NewSalesOrderRepo(appDB)
	_, ctx := newTestTenant()
	now := time.Now()
	const own = "cb_frozen_delivery"

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tid := tenant.IDFromContext(ctx)
		w := &invDomain.Warehouse{TenantID: tid, Name: "W", Active: true, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewWarehouseRepo(db).Create(ctx, w); err != nil {
			return err
		}
		order := func(key, method string, delivery *omsDomain.LocalDelivery) error {
			o := omsDomain.SalesOrder{TenantID: tid, WarehouseID: w.ID, CurrencyCode: "EUR", Number: key, ShippingMethod: method,
				Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: now, CreatedAt: now}
			o.BookLocalDelivery(delivery)
			return repositories.NewSalesOrderRepo(db).Create(ctx, &o)
		}
		day := func(d, slot string) *omsDomain.LocalDelivery {
			date, _ := time.Parse(time.DateOnly, d)
			return &omsDomain.LocalDelivery{Date: date, Slot: omsDomain.DeliverySlot{Start: slot, End: "22:00"}}
		}
		for _, step := range []error{
			order("late", own, day("2026-12-13", "09:00")),
			order("early", own, day("2026-12-12", "14:00")),
			order("first", "other_method", day("2026-12-12", "09:00")),
			order("unbooked", own, nil),
			order("postnl", "postnl", nil),
			order("blank", "", nil),
		} {
			if step != nil {
				return step
			}
		}
		return nil
	}))

	list := func(f *omsDomain.FrozenFilter, sort omsDomain.SalesOrderSortField) ([]string, int64) {
		t.Helper()
		var out []string
		var count int64
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
			filter := omsDomain.ListSalesOrdersFilter{AwaitingPacking: true, Frozen: f, SortBy: sort, SortDir: omsDomain.SortAsc}
			orders, _, err := appRepo.List(ctx, filter)
			if err != nil {
				return err
			}
			for _, o := range orders {
				out = append(out, o.Number)
			}
			count, err = appRepo.Count(ctx, filter)
			return err
		}))
		return out, count
	}

	frozen, count := list(&omsDomain.FrozenFilter{OwnDeliveryMethods: []string{own}, Has: true}, omsDomain.SalesOrderSortDelivery)
	assert.Equal(t, []string{"first", "early", "late", "unbooked"}, frozen, "by delivery date then slot; not booked yet last")
	assert.Equal(t, int64(4), count)

	regular, _ := list(&omsDomain.FrozenFilter{OwnDeliveryMethods: []string{own}, Has: false}, "")
	assert.ElementsMatch(t, []string{"postnl", "blank"}, regular)

	booked, _ := list(&omsDomain.FrozenFilter{Has: true}, "")
	assert.ElementsMatch(t, []string{"first", "early", "late"}, booked, "no own-delivery methods: an appointment alone counts")
	rest, _ := list(&omsDomain.FrozenFilter{Has: false}, "")
	assert.ElementsMatch(t, []string{"unbooked", "postnl", "blank"}, rest)

	// The frozen queue's day chips and one day's list (#127): counted on
	// the server, so a queue past one page still counts every day.
	frozenOnly := &omsDomain.FrozenFilter{OwnDeliveryMethods: []string{own}, Has: true}
	var days []omsDomain.DeliveryDayCount
	var unscheduled, sat []string
	require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
		var err error
		if days, err = appRepo.CountByDeliveryDay(ctx, omsDomain.ListSalesOrdersFilter{AwaitingPacking: true, Frozen: frozenOnly}); err != nil {
			return err
		}
		orders, _, err := appRepo.List(ctx, omsDomain.ListSalesOrdersFilter{AwaitingPacking: true, Frozen: frozenOnly, DeliveryUnscheduled: true})
		if err != nil {
			return err
		}
		for _, o := range orders {
			unscheduled = append(unscheduled, o.Number)
		}
		d := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
		orders, _, err = appRepo.List(ctx, omsDomain.ListSalesOrdersFilter{AwaitingPacking: true, Frozen: frozenOnly, DeliveryFrom: &d, DeliveryTo: &d})
		for _, o := range orders {
			sat = append(sat, o.Number)
		}
		return err
	}))
	require.Len(t, days, 3)
	require.NotNil(t, days[0].Date)
	assert.Equal(t, "2026-12-12", days[0].Date.Format(time.DateOnly))
	assert.Equal(t, int64(2), days[0].Count)
	assert.Equal(t, "2026-12-13", days[1].Date.Format(time.DateOnly))
	assert.Equal(t, int64(1), days[1].Count)
	assert.Nil(t, days[2].Date, "not booked yet last")
	assert.Equal(t, int64(1), days[2].Count)
	assert.Equal(t, []string{"unbooked"}, unscheduled)
	assert.ElementsMatch(t, []string{"first", "early"}, sat)
}
