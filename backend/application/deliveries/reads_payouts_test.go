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
	s := newPayouts(t, 3, nil)
	s.payouts.stored["p-1"] = &deliveriesDomain.Payout{ID: "p-1", Lines: []deliveriesDomain.PayoutLine{{SalesOrderID: "so-1"}, {SalesOrderID: "so-2"}}}
	s.payouts.list = []deliveriesDomain.Payout{{ID: "p-1"}}
	s.payouts.total = 31
	s.customers["so-1"] = "cust-1"
	uc := s.uc()
	ctx := ctxAs(tenant.RoleCustomerUser)

	page, err := uc.List(ctx, "c-1", 2, 10)
	require.NoError(t, err)
	assert.Equal(t, deliveriesDomain.PayoutPage{Limit: 10, Offset: 10}, s.payouts.listed, "page 2 of 10")
	assert.Equal(t, int64(31), page.Total)
	assert.Len(t, page.Items, 1)

	p, err := uc.Get(ctx, "p-1")
	require.NoError(t, err)
	assert.Equal(t, "p-1", p.ID)
	assert.Equal(t, "cust-1", p.Lines[0].CustomerID, "each delivery links to its order's customer")
	assert.Empty(t, p.Lines[1].CustomerID)
	_, err = uc.Get(ctx, "p-x")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutNotFound))
}

func TestPayouts_ListPageBounds(t *testing.T) {
	s := newPayouts(t, 1, nil)

	_, err := s.uc().List(ctxAs(tenant.RoleCustomerUser), "c-1", 0, 0)

	require.NoError(t, err)
	assert.Equal(t, deliveriesDomain.PayoutPage{Limit: deliveries.DefaultPayoutsPerPage, Offset: 0}, s.payouts.listed)
}
