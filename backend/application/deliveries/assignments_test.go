package deliveries_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func ordersFixture() fakeOrders {
	return fakeOrders{
		"so-booked": {ID: "so-booked", TenantID: "tenant-1", Number: "1001", ShippingMethod: "own_van", ShippingMethodTitle: "Own van",
			Shipping:      omsDomain.Address{FirstName: "Jane", LastName: "Doe", Address1: "Damrak 1", City: "Amsterdam"},
			LocalDelivery: &omsDomain.LocalDelivery{Date: day("2026-12-12")}},
		"so-plain": {ID: "so-plain", TenantID: "tenant-1", Number: "1002", ShippingMethod: "flat_rate",
			Billing: omsDomain.Address{Company: "Acme", City: "Utrecht"}},
		"so-paid": {ID: "so-paid", TenantID: "tenant-1", Number: "1003"},
	}
}

func assignUC(t *testing.T, assignments *fakeAssignmentRepo, payouts *fakePayoutRepo, courier *deliveriesDomain.Courier, outbox *eventrecordtest.Outbox) *deliveries.AssignmentsUseCase {
	return deliveries.NewAssignmentsUseCase(newMockGormDB(t, 4), ordersFixture(), newFakeCourierRepo(courier), assignments, payouts, outbox, clock)
}

func TestAssign_GivesOrdersToTheCourierOnTheirDay(t *testing.T) {
	repo := newFakeAssignmentRepo()
	outbox := &eventrecordtest.Outbox{}
	uc := assignUC(t, repo, newFakePayoutRepo(map[string]string{"so-paid": "p-1"}), courierJan(true), outbox)

	res, err := uc.Assign(ctxAs(tenant.RoleCustomerUser), deliveries.AssignInput{
		SalesOrderIDs: []string{"so-booked", "so-plain", "so-paid", "so-missing", "so-booked"}, CourierID: "c-1",
	})

	require.NoError(t, err)
	require.Len(t, res.Assigned, 2)
	booked := repo.byOrder["so-booked"]
	assert.Equal(t, day("2026-12-12"), booked.DeliveryDate, "the booked delivery day")
	assert.Equal(t, "Jane Doe", booked.RecipientName)
	assert.Equal(t, "Amsterdam", booked.RecipientCity)
	assert.Equal(t, "1001", booked.OrderNumber)
	assert.Equal(t, "own_van", booked.ShippingMethod)
	plain := repo.byOrder["so-plain"]
	assert.Equal(t, day("2026-12-09"), plain.DeliveryDate, "today when nothing is booked")
	assert.Equal(t, "Acme", plain.RecipientName, "billing address when there's no shipping one")
	require.Len(t, res.Skipped, 2)
	skipped := map[string]error{}
	for _, s := range res.Skipped {
		skipped[s.SalesOrderID] = s.Err
	}
	assert.True(t, errors.Is(skipped["so-paid"], deliveriesDomain.ErrAssignmentPaid))
	assert.True(t, errors.Is(skipped["so-missing"], omsDomain.ErrSalesOrderNotFound))
	assert.Equal(t, []string{"deliveries.assignment.assigned", "deliveries.assignment.assigned"}, outbox.Subjects())
}

func TestAssign_AChosenDayWinsAndReassigningKeepsTheKm(t *testing.T) {
	repo := newFakeAssignmentRepo(deliveriesDomain.Assignment{SalesOrderID: "so-booked", CourierID: "c-old", DeliveryDate: day("2026-12-12"), DistanceMeters: intp(8000)})
	outbox := &eventrecordtest.Outbox{}
	uc := assignUC(t, repo, newFakePayoutRepo(nil), courierJan(true), outbox)
	chosen := day("2026-12-13")

	_, err := uc.Assign(ctxAs(tenant.RoleCustomerUser), deliveries.AssignInput{SalesOrderIDs: []string{"so-booked"}, CourierID: "c-1", DeliveryDate: &chosen})

	require.NoError(t, err)
	a := repo.byOrder["so-booked"]
	assert.Equal(t, "c-1", a.CourierID)
	assert.Equal(t, chosen, a.DeliveryDate)
	assert.Equal(t, 8000, *a.DistanceMeters)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, [2]any{"c-old", "c-1"}, e.Changes()["courier_id"])
}

func TestAssign_RefusesAnArchivedOrUnknownCourier(t *testing.T) {
	uc := assignUC(t, newFakeAssignmentRepo(), newFakePayoutRepo(nil), courierJan(false), &eventrecordtest.Outbox{})
	_, err := uc.Assign(ctxAs(tenant.RoleCustomerUser), deliveries.AssignInput{SalesOrderIDs: []string{"so-plain"}, CourierID: "c-1"})
	assert.True(t, errors.Is(err, deliveriesDomain.ErrAssignmentCourierArchived))

	uc = assignUC(t, newFakeAssignmentRepo(), newFakePayoutRepo(nil), courierJan(true), &eventrecordtest.Outbox{})
	_, err = uc.Assign(ctxAs(tenant.RoleCustomerUser), deliveries.AssignInput{SalesOrderIDs: []string{"so-plain"}, CourierID: "c-other"})
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierNotFound))
}

func TestUnassign_SkipsPaidAndUnassignedOrders(t *testing.T) {
	repo := newFakeAssignmentRepo(
		deliveriesDomain.Assignment{SalesOrderID: "so-1", CourierID: "c-1"},
		deliveriesDomain.Assignment{SalesOrderID: "so-paid", CourierID: "c-1"},
	)
	outbox := &eventrecordtest.Outbox{}
	uc := assignUC(t, repo, newFakePayoutRepo(map[string]string{"so-paid": "p-1"}), courierJan(true), outbox)

	skipped, err := uc.Unassign(ctxAs(tenant.RoleCustomerUser), []string{"so-1", "so-paid", "so-none"})

	require.NoError(t, err)
	assert.NotContains(t, repo.byOrder, "so-1")
	assert.Contains(t, repo.byOrder, "so-paid")
	require.Len(t, skipped, 2)
	assert.True(t, errors.Is(skipped[0].Err, deliveriesDomain.ErrAssignmentPaid))
	assert.True(t, errors.Is(skipped[1].Err, deliveriesDomain.ErrAssignmentNotFound))
	assert.Equal(t, []string{"deliveries.assignment.unassigned"}, outbox.Subjects())
}

func TestUpdateAssignment_SetsTheKmAndDay(t *testing.T) {
	repo := newFakeAssignmentRepo(deliveriesDomain.Assignment{SalesOrderID: "so-1", CourierID: "c-1", DeliveryDate: day("2026-12-12")})
	outbox := &eventrecordtest.Outbox{}
	uc := assignUC(t, repo, newFakePayoutRepo(nil), courierJan(true), outbox)
	moved := day("2026-12-14")

	a, err := uc.Update(ctxAs(tenant.RoleCustomerUser), "so-1", deliveries.UpdateAssignmentInput{DeliveryDate: &moved, DistanceMeters: intp(4200)})

	require.NoError(t, err)
	assert.Equal(t, 4200, *a.DistanceMeters)
	assert.Equal(t, moved, repo.byOrder["so-1"].DeliveryDate)
	e, err := outbox.Only()
	require.NoError(t, err)
	assert.Contains(t, e.Changes(), "distance_meters")
	assert.Contains(t, e.Changes(), "delivery_date")

	_, err = uc.Update(ctxAs(tenant.RoleCustomerUser), "so-1", deliveries.UpdateAssignmentInput{ClearDistance: true})
	require.NoError(t, err)
	assert.Nil(t, repo.byOrder["so-1"].DistanceMeters)
}

func TestUpdateAssignment_Refuses(t *testing.T) {
	repo := newFakeAssignmentRepo(deliveriesDomain.Assignment{SalesOrderID: "so-paid", CourierID: "c-1"}, deliveriesDomain.Assignment{SalesOrderID: "so-1", CourierID: "c-1"})
	uc := assignUC(t, repo, newFakePayoutRepo(map[string]string{"so-paid": "p-1"}), courierJan(true), &eventrecordtest.Outbox{})
	ctx := ctxAs(tenant.RoleCustomerUser)

	_, err := uc.Update(ctx, "so-paid", deliveries.UpdateAssignmentInput{DistanceMeters: intp(1)})
	assert.True(t, errors.Is(err, deliveriesDomain.ErrAssignmentPaid))
	_, err = uc.Update(ctx, "so-1", deliveries.UpdateAssignmentInput{DistanceMeters: intp(-1)})
	assert.True(t, errors.Is(err, deliveriesDomain.ErrAssignmentInvalidDistance))
	_, err = uc.Update(ctx, "so-none", deliveries.UpdateAssignmentInput{})
	assert.True(t, errors.Is(err, deliveriesDomain.ErrAssignmentNotFound))
}
