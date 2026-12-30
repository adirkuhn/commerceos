package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// emailLocks records the guest emails an import waited its turn on, and
// what the customer lookup had seen by then.
type emailLocks struct {
	locked      []string
	lookedUpYet []bool
	customers   *stubOrdersCustomerRepo
	err         error
}

func (l *emailLocks) LockEmail(_ context.Context, email string) error {
	l.locked = append(l.locked, email)
	l.lookedUpYet = append(l.lookedUpYet, len(l.customers.created) > 0)
	return l.err
}

// A guest's order waits its turn on the buyer's email before looking the
// buyer up, so two imports at once make one customer, not two (#384).
func TestImportWooOrders_aGuestOrderWaitsItsTurnOnTheEmailBeforeLookingUp(t *testing.T) {
	h := newOrdersHarness(nil)
	h.wooClient.getOrderResult = ptrWooOrder(simpleWooOrder()) // a guest: no Woo customer id
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A"}
	locks := &emailLocks{customers: h.customerRepo}
	uc := h.newImportUseCase(t, 5).WithCustomerEmailLock(locks)

	result, err := uc.ExecuteOne(context.Background(), appchannels.FetchWooOrderInput{
		ConnectionID: "conn-1", ExternalOrderID: "501", DefaultWarehouseID: "warehouse-1",
	})

	require.NoError(t, err)
	assert.True(t, result.Created)
	assert.Equal(t, []string{"jane@example.com"}, locks.locked)
	assert.Equal(t, []bool{false}, locks.lookedUpYet, "the lock comes before the customer is made")
}

func TestImportWooOrders_aFailedEmailLockImportsNothing(t *testing.T) {
	h := newOrdersHarness(nil)
	h.wooClient.getOrderResult = ptrWooOrder(simpleWooOrder())
	locks := &emailLocks{customers: h.customerRepo, err: assert.AnError}
	uc := h.newImportUseCase(t, 2).WithCustomerEmailLock(locks)

	result, err := uc.ExecuteOne(context.Background(), appchannels.FetchWooOrderInput{
		ConnectionID: "conn-1", ExternalOrderID: "501", DefaultWarehouseID: "warehouse-1",
	})

	require.NoError(t, err)
	assert.NotEmpty(t, result.Errors)
	assert.Empty(t, h.customerRepo.created)
	assert.Empty(t, h.salesOrderRepo.created)
}
