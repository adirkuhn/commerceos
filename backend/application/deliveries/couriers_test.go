package deliveries_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func courierInput() deliveriesDomain.CourierInput {
	return deliveriesDomain.CourierInput{Name: "Jan", Kind: deliveriesDomain.CourierPerson, CurrencyCode: "EUR", DefaultRate: deliveriesDomain.Rate{FixedMinor: 500}}
}

func TestCouriers_CreateRecordsTheEvent(t *testing.T) {
	repo := newFakeCourierRepo()
	outbox := &eventrecordtest.Outbox{}
	uc := deliveries.NewCouriersUseCase(newMockGormDB(t, 1), repo, newFakeAssignmentRepo(), outbox, clock)

	c, err := uc.Create(ctxAs(tenant.RoleCustomerOwner), courierInput())

	require.NoError(t, err)
	assert.Equal(t, "tenant-1", c.TenantID)
	assert.Equal(t, fixedNow, c.CreatedAt)
	assert.Contains(t, repo.byID, c.ID)
	assert.Equal(t, []string{"deliveries.courier.created"}, outbox.Subjects())
}

func TestCouriers_CreateRejectsInvalidInput(t *testing.T) {
	uc := deliveries.NewCouriersUseCase(newMockGormDB(t, 1), newFakeCourierRepo(), newFakeAssignmentRepo(), &eventrecordtest.Outbox{}, clock)
	in := courierInput()
	in.Name = ""

	_, err := uc.Create(ctxAs(tenant.RoleCustomerOwner), in)

	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierNameRequired))
}

func TestCouriers_WritesAreForAdminsOnly(t *testing.T) {
	uc := deliveries.NewCouriersUseCase(newMockGormDB(t, 0), newFakeCourierRepo(courierJan(true)), newFakeAssignmentRepo(), &eventrecordtest.Outbox{}, clock)
	ctx := ctxAs(tenant.RoleCustomerUser)

	_, err := uc.Create(ctx, courierInput())
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierForbidden))
	_, err = uc.Update(ctx, "c-1", courierInput())
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierForbidden))
	assert.True(t, errors.Is(uc.Delete(ctx, "c-1"), deliveriesDomain.ErrCourierForbidden))
}

func TestCouriers_UpdateRecordsWhatChanged(t *testing.T) {
	repo := newFakeCourierRepo(courierJan(true))
	outbox := &eventrecordtest.Outbox{}
	uc := deliveries.NewCouriersUseCase(newMockGormDB(t, 1), repo, newFakeAssignmentRepo(), outbox, clock)
	in := courierInput()
	in.VATRateBasisPoints = 900
	archived := false
	in.Active = &archived

	c, err := uc.Update(ctxAs(tenant.RoleCustomerAdmin), "c-1", in)

	require.NoError(t, err)
	assert.False(t, c.Active)
	assert.Empty(t, c.MethodRates)
	e, err := outbox.Only()
	require.NoError(t, err)
	changes := e.Changes()
	assert.Contains(t, changes, "vat_rate_basis_points")
	assert.Contains(t, changes, "active")
	assert.Contains(t, changes, "method_rates")
	assert.NotContains(t, changes, "name")
}

func TestCouriers_DeleteOnlyWithoutDeliveries(t *testing.T) {
	assigned := newFakeAssignmentRepo(deliveriesDomain.Assignment{SalesOrderID: "so-1", CourierID: "c-1"})
	repo := newFakeCourierRepo(courierJan(true))
	uc := deliveries.NewCouriersUseCase(newMockGormDB(t, 2), repo, assigned, &eventrecordtest.Outbox{}, clock)

	err := uc.Delete(ctxAs(tenant.RoleCustomerOwner), "c-1")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierInUse))
	assert.Empty(t, repo.deleted)

	outbox := &eventrecordtest.Outbox{}
	uc = deliveries.NewCouriersUseCase(newMockGormDB(t, 1), repo, newFakeAssignmentRepo(), outbox, clock)
	require.NoError(t, uc.Delete(ctxAs(tenant.RoleCustomerOwner), "c-1"))
	assert.Equal(t, []string{"c-1"}, repo.deleted)
	assert.Equal(t, []string{"deliveries.courier.deleted"}, outbox.Subjects())
}
