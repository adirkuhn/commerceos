package deliveries_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestAssignToCourier_assignsAndSkipsQuietly(t *testing.T) {
	repo := newFakeAssignmentRepo()
	uc := assignUC(t, repo, newFakePayoutRepo(map[string]string{"so-paid": "p-1"}), courierJan(true), &eventrecordtest.Outbox{})

	err := uc.AssignToCourier(ctxAs(tenant.RoleCustomerUser), []string{"so-booked", "so-paid"}, "c-1")

	require.NoError(t, err)
	assert.Equal(t, "c-1", repo.byOrder["so-booked"].CourierID)
	_, paid := repo.byOrder["so-paid"]
	assert.False(t, paid)
}

func TestAssignToCourier_archivedCourierFails(t *testing.T) {
	uc := assignUC(t, newFakeAssignmentRepo(), newFakePayoutRepo(nil), courierJan(false), &eventrecordtest.Outbox{})
	err := uc.AssignToCourier(ctxAs(tenant.RoleCustomerUser), []string{"so-booked"}, "c-1")
	assert.ErrorIs(t, err, deliveriesDomain.ErrAssignmentCourierArchived)
}
