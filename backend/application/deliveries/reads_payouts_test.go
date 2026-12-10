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

func TestCouriers_Reads(t *testing.T) {
	uc := deliveries.NewCouriersUseCase(newMockGormDB(t, 3), newFakeCourierRepo(courierJan(true)), newFakeAssignmentRepo(), &eventrecordtest.Outbox{}, clock)
	ctx := ctxAs(tenant.RoleCustomerUser)

	list, err := uc.List(ctx)
	require.NoError(t, err)
	assert.Len(t, list, 1)
	c, err := uc.Get(ctx, "c-1")
	require.NoError(t, err)
	assert.Equal(t, "Jan", c.Name)
	_, err = uc.Get(ctx, "c-x")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierNotFound))
}

func TestAssignments_ForOrders(t *testing.T) {
	uc := assignUC(t, december(), newFakePayoutRepo(nil), courierJan(true), &eventrecordtest.Outbox{})

	got, err := uc.ForOrders(ctxAs(tenant.RoleCustomerUser), []string{"so-1", "so-1", "so-none"})

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "c-1", got[0].CourierID)
}

func TestPayouts_Reads(t *testing.T) {
	payouts := newFakePayoutRepo(nil)
	payouts.stored["p-1"] = &deliveriesDomain.Payout{ID: "p-1"}
	uc := deliveries.NewPayoutsUseCase(newMockGormDB(t, 3), newFakeCourierRepo(), december(), payouts, &eventrecordtest.Outbox{}, clock)
	ctx := ctxAs(tenant.RoleCustomerUser)

	_, err := uc.List(ctx, "c-1")
	require.NoError(t, err)
	p, err := uc.Get(ctx, "p-1")
	require.NoError(t, err)
	assert.Equal(t, "p-1", p.ID)
	_, err = uc.Get(ctx, "p-x")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutNotFound))
}
