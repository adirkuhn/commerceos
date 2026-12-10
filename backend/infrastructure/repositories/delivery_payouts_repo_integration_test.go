//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestDeliveryPayoutRepos_Integration covers couriers with their rates,
// assignments by courier and period, and payouts: an order on a payout
// can't be paid again until that payout is voided. Read and written as
// the RLS-bound app role; another tenant sees none of it.
func TestDeliveryPayoutRepos_Integration(t *testing.T) {
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	couriers := repositories.NewCourierRepo(appDB)
	assignments := repositories.NewDeliveryAssignmentRepo(appDB)
	payouts := repositories.NewDeliveryPayoutRepo(appDB)
	orders := repositories.NewSalesOrderRepo(db)
	tenantID, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	_, warehouseID := seedProductSKUWarehouse(t, db, ctx)

	day := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		require.NoError(t, err)
		return d
	}
	in := func(ctx context.Context, fn func(ctx context.Context) error) error {
		return tenant.WithTenant(ctx, appDB, fn)
	}
	order := func(number string) string {
		t.Helper()
		var id string
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			o := omsDomain.SalesOrder{TenantID: tenantID, WarehouseID: warehouseID, Number: number, CurrencyCode: "EUR",
				Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: time.Now(), CreatedAt: time.Now()}
			err := orders.Create(ctx, &o)
			id = o.ID
			return err
		}))
		return id
	}

	// Couriers and their rates.
	c, err := deliveriesDomain.NewCourier(tenantID, deliveriesDomain.CourierInput{
		Name: "Jan", Kind: deliveriesDomain.CourierPerson, CurrencyCode: "EUR", VATRateBasisPoints: 2100,
		DefaultRate: deliveriesDomain.Rate{FixedMinor: 500},
		MethodRates: map[string]deliveriesDomain.Rate{"cb_frozen_delivery": {FixedMinor: 300, PerKmMinor: 40}},
	})
	require.NoError(t, err)
	require.NoError(t, in(ctx, func(ctx context.Context) error { return couriers.Create(ctx, c) }))
	require.NotEmpty(t, c.ID)

	var got *deliveriesDomain.Courier
	require.NoError(t, in(ctx, func(ctx context.Context) error { got, err = couriers.Get(ctx, c.ID); return err }))
	assert.Equal(t, c.MethodRates, got.MethodRates)
	assert.Equal(t, deliveriesDomain.Rate{FixedMinor: 500}, got.DefaultRate)
	assert.Equal(t, 2100, got.VATRateBasisPoints)

	got.MethodRates = map[string]deliveriesDomain.Rate{"own_van": {PerKmMinor: 50}}
	got.Active = false
	require.NoError(t, in(ctx, func(ctx context.Context) error { return couriers.Update(ctx, got) }))
	var list []deliveriesDomain.Courier
	require.NoError(t, in(ctx, func(ctx context.Context) error { list, err = couriers.List(ctx); return err }))
	require.Len(t, list, 1)
	assert.Equal(t, map[string]deliveriesDomain.Rate{"own_van": {PerKmMinor: 50}}, list[0].MethodRates, "rates replaced")
	assert.False(t, list[0].Active)

	require.NoError(t, in(otherCtx, func(ctx context.Context) error { list, err = couriers.List(ctx); return err }))
	assert.Empty(t, list, "another tenant sees no couriers")
	err = in(otherCtx, func(ctx context.Context) error { _, err := couriers.Get(ctx, c.ID); return err })
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierNotFound))

	// Assignments.
	so1, so2, so3 := order("1001"), order("1002"), order("1003")
	assign := func(orderID, number, date string, meters *int) {
		t.Helper()
		a := deliveriesDomain.Assignment{TenantID: tenantID, SalesOrderID: orderID, CourierID: c.ID, DeliveryDate: day(date),
			DistanceMeters: meters, OrderNumber: number, ShippingMethod: "own_van", RecipientName: "Jane", RecipientCity: "Utrecht",
			AssignedAt: time.Now(), UpdatedAt: time.Now()}
		require.NoError(t, in(ctx, func(ctx context.Context) error { return assignments.Upsert(ctx, &a) }))
	}
	km := 12_500
	assign(so1, "1001", "2026-12-05", nil)
	assign(so2, "1002", "2026-12-12", &km)
	assign(so3, "1003", "2027-01-02", nil)
	assign(so1, "1001", "2026-12-06", &km) // reassign moves the day in place

	var inDec []deliveriesDomain.Assignment
	require.NoError(t, in(ctx, func(ctx context.Context) error {
		inDec, err = assignments.ListForCourier(ctx, c.ID, day("2026-12-01"), day("2026-12-31"))
		return err
	}))
	require.Len(t, inDec, 2)
	assert.Equal(t, day("2026-12-06"), inDec[0].DeliveryDate)
	assert.Equal(t, 12_500, *inDec[1].DistanceMeters)
	assert.Equal(t, "Utrecht", inDec[1].RecipientCity)

	var n int64
	require.NoError(t, in(ctx, func(ctx context.Context) error { n, err = assignments.CountForCourier(ctx, c.ID); return err }))
	assert.Equal(t, int64(3), n)
	var forOrders []deliveriesDomain.Assignment
	require.NoError(t, in(ctx, func(ctx context.Context) error {
		forOrders, err = assignments.ListForOrders(ctx, []string{so3})
		return err
	}))
	require.Len(t, forOrders, 1)
	require.NoError(t, in(ctx, func(ctx context.Context) error { return assignments.Delete(ctx, so3) }))
	err = in(ctx, func(ctx context.Context) error { _, err := assignments.Get(ctx, so3); return err })
	assert.True(t, errors.Is(err, deliveriesDomain.ErrAssignmentNotFound))

	// Payouts: never twice for the same order, until voided.
	s := deliveriesDomain.NewStatement(list0(t, in, ctx, couriers, c.ID), day("2026-12-01"), day("2026-12-31"), inDec, nil)
	p, err := deliveriesDomain.NewPayout(s, []string{so1, so2}, "INV-12", "", time.Now().UTC())
	require.NoError(t, err)
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.Create(ctx, p) }))

	again, err := deliveriesDomain.NewPayout(s, []string{so2}, "", "", time.Now().UTC())
	require.NoError(t, err)
	err = in(ctx, func(ctx context.Context) error { return payouts.Create(ctx, again) })
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutAlreadyPaid), "the database refuses paying an order twice: %v", err)

	var paidBy map[string]string
	require.NoError(t, in(ctx, func(ctx context.Context) error {
		paidBy, err = payouts.PaidBy(ctx, []string{so1, so2, so3})
		return err
	}))
	assert.Equal(t, map[string]string{so1: p.ID, so2: p.ID}, paidBy)

	var read *deliveriesDomain.Payout
	require.NoError(t, in(ctx, func(ctx context.Context) error { read, err = payouts.Get(ctx, p.ID); return err }))
	assert.Equal(t, p.Totals, read.Totals)
	assert.Equal(t, "INV-12", read.InvoiceReference)
	require.Len(t, read.Lines, 2)
	assert.Equal(t, day("2026-12-06"), read.Lines[0].DeliveryDate)
	assert.Equal(t, day("2026-12-01"), read.PeriodFrom)

	require.NoError(t, read.Void(time.Now().UTC()))
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.Void(ctx, read) }))
	require.NoError(t, in(ctx, func(ctx context.Context) error { paidBy, err = payouts.PaidBy(ctx, []string{so1, so2}); return err }))
	assert.Empty(t, paidBy, "voiding frees the deliveries")
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.Create(ctx, again) }), "and they can be paid again")

	var history []deliveriesDomain.Payout
	require.NoError(t, in(ctx, func(ctx context.Context) error { history, err = payouts.List(ctx, c.ID); return err }))
	assert.Len(t, history, 2)
	require.NoError(t, in(otherCtx, func(ctx context.Context) error { history, err = payouts.List(ctx, c.ID); return err }))
	assert.Empty(t, history, "another tenant sees no payouts")
}

func list0(t *testing.T, in func(context.Context, func(context.Context) error) error, ctx context.Context, repo *repositories.CourierRepo, id string) *deliveriesDomain.Courier {
	t.Helper()
	var c *deliveriesDomain.Courier
	require.NoError(t, in(ctx, func(ctx context.Context) error {
		var err error
		c, err = repo.Get(ctx, id)
		return err
	}))
	return c
}
