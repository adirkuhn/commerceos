//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// TestDeliveryPayoutRepos_Integration covers couriers with their rates,
// assignments by courier and period, and payouts: an order on a payout
// can't be paid again until that payout is voided. Read and written as
// the RLS-bound app role; another tenant sees none of it.
func TestDeliveryPayoutRepos_Integration(t *testing.T) {
	t.Parallel()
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

	// Payouts: created to pay, never twice for the same order until voided.
	s := deliveriesDomain.NewStatement(list0(t, in, ctx, couriers, c.ID), day("2026-12-01"), day("2026-12-31"), inDec, nil)
	p, err := deliveriesDomain.NewPayout(s, []string{so1, so2}, "december", time.Now().UTC())
	require.NoError(t, err)
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.Create(ctx, p) }))

	again, err := deliveriesDomain.NewPayout(s, []string{so2}, "", time.Now().UTC())
	require.NoError(t, err)
	err = in(ctx, func(ctx context.Context) error { return payouts.Create(ctx, again) })
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutAlreadyPaid), "the database refuses paying an order twice: %v", err)

	var paidBy map[string]string
	require.NoError(t, in(ctx, func(ctx context.Context) error {
		paidBy, err = payouts.PaidBy(ctx, []string{so1, so2, so3})
		return err
	}))
	assert.Equal(t, map[string]string{so1: p.ID, so2: p.ID}, paidBy, "a payment still to pay holds its deliveries too")

	var read *deliveriesDomain.Payout
	require.NoError(t, in(ctx, func(ctx context.Context) error { read, err = payouts.Get(ctx, p.ID); return err }))
	assert.Equal(t, p.Totals, read.Totals)
	assert.Equal(t, deliveriesDomain.PayoutOpen, read.Status)
	assert.Nil(t, read.PaidAt)
	assert.Nil(t, read.PaidOn)
	assert.Equal(t, 2, read.Deliveries)
	require.Len(t, read.Lines, 2)
	assert.Equal(t, day("2026-12-06"), read.Lines[0].DeliveryDate)
	assert.Equal(t, "Jane", read.Lines[0].RecipientName)
	assert.Equal(t, "Utrecht", read.Lines[0].RecipientCity)
	assert.Equal(t, day("2026-12-01"), read.PeriodFrom)

	// Marked paid.
	require.NoError(t, read.MarkPaid(deliveriesDomain.MarkPaidInput{InvoiceReference: "INV-12", PaidOn: day("2026-12-20")}, time.Now().UTC()))
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.MarkPaid(ctx, read) }))
	require.NoError(t, in(ctx, func(ctx context.Context) error { read, err = payouts.Get(ctx, p.ID); return err }))
	assert.Equal(t, deliveriesDomain.PayoutPaid, read.Status)
	assert.Equal(t, "INV-12", read.InvoiceReference)
	assert.Equal(t, day("2026-12-20"), *read.PaidOn)
	require.NotNil(t, read.PaidAt)

	// Proofs of payment.
	f, err := deliveriesDomain.NewPayoutFile(read, "transfer.pdf", "application/pdf", 9, "https://files/transfer.pdf", time.Now().UTC())
	require.NoError(t, err)
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.AddFile(ctx, f) }))
	require.NotEmpty(t, f.ID)
	require.NoError(t, in(ctx, func(ctx context.Context) error { read, err = payouts.Get(ctx, p.ID); return err }))
	require.Len(t, read.Files, 1)
	assert.Equal(t, "transfer.pdf", read.Files[0].FileName)
	var gotFile *deliveriesDomain.PayoutFile
	require.NoError(t, in(ctx, func(ctx context.Context) error { gotFile, err = payouts.GetFile(ctx, p.ID, f.ID); return err }))
	assert.Equal(t, "https://files/transfer.pdf", gotFile.URL)
	err = in(otherCtx, func(ctx context.Context) error { _, err := payouts.GetFile(ctx, p.ID, f.ID); return err })
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutFileNotFound), "another tenant can't see the file")
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.RemoveFile(ctx, p.ID, f.ID) }))
	err = in(ctx, func(ctx context.Context) error { return payouts.RemoveFile(ctx, p.ID, f.ID) })
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutFileNotFound))

	require.NoError(t, read.Void(time.Now().UTC()))
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.Void(ctx, read) }))
	require.NoError(t, in(ctx, func(ctx context.Context) error { paidBy, err = payouts.PaidBy(ctx, []string{so1, so2}); return err }))
	assert.Empty(t, paidBy, "voiding frees the deliveries")
	require.NoError(t, in(ctx, func(ctx context.Context) error { return payouts.Create(ctx, again) }), "and they can be paid again")

	var history []deliveriesDomain.Payout
	var total int64
	require.NoError(t, in(ctx, func(ctx context.Context) error {
		history, total, err = payouts.List(ctx, c.ID, deliveriesDomain.PayoutPage{Limit: 1})
		return err
	}))
	assert.Equal(t, int64(2), total)
	require.Len(t, history, 1, "one page")
	assert.Equal(t, again.ID, history[0].ID, "newest first")
	assert.Equal(t, 1, history[0].Deliveries)
	require.NoError(t, in(ctx, func(ctx context.Context) error {
		history, _, err = payouts.List(ctx, c.ID, deliveriesDomain.PayoutPage{Limit: 1, Offset: 1})
		return err
	}))
	require.Len(t, history, 1)
	assert.Equal(t, p.ID, history[0].ID)
	assert.Equal(t, 2, history[0].Deliveries)
	require.NoError(t, in(otherCtx, func(ctx context.Context) error {
		history, total, err = payouts.List(ctx, c.ID, deliveriesDomain.PayoutPage{Limit: 10})
		return err
	}))
	assert.Empty(t, history, "another tenant sees no payouts")
	assert.Zero(t, total)

	// Each order's customer, for links; none for a guest order.
	now := time.Now()
	cust := &customersDomain.Customer{TenantID: tenantID, FirstName: "Ana", DateCreated: now, DateModified: now}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		if err := repositories.NewCustomerRepo(db).Create(ctx, cust); err != nil {
			return err
		}
		tx, _ := txctx.FromContext(ctx)
		return tx.Exec("UPDATE sales_orders SET customer_id = ? WHERE id = ?", cust.ID, so1).Error
	}))
	var customers map[string]string
	require.NoError(t, in(ctx, func(ctx context.Context) error {
		customers, err = repositories.NewOrderCustomerReader(appDB).CustomerIDs(ctx, []string{so1, so2})
		return err
	}))
	assert.Equal(t, map[string]string{so1: cust.ID}, customers)
	require.NoError(t, in(otherCtx, func(ctx context.Context) error {
		customers, err = repositories.NewOrderCustomerReader(appDB).CustomerIDs(ctx, []string{so1})
		return err
	}))
	assert.Empty(t, customers, "another tenant's orders are not read")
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
