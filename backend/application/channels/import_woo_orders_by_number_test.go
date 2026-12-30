package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

func byNumber(number, externalID string) appchannels.FetchWooOrderByNumberInput {
	return appchannels.FetchWooOrderByNumberInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "warehouse-1", Number: number, ExternalOrderID: externalID,
	}
}

func TestImportWooOrders_ExecuteByNumber_readsAnOrderWhoseNumberIsItsID(t *testing.T) {
	h := newOrdersHarness(nil)
	h.wooClient.getOrderResult = ptrWooOrder(simpleWooOrder())
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A"}
	uc := h.newImportUseCase(t, 5)

	result, err := uc.ExecuteByNumber(context.Background(), byNumber("501", ""))

	require.NoError(t, err)
	assert.Equal(t, []string{"501"}, h.wooClient.getOrderCalled)
	assert.Empty(t, h.wooClient.searchCalled, "no search when the number is the order's id")
	assert.True(t, result.Created)
	assert.Equal(t, "sales-order-1", result.SalesOrderID)
}

func TestImportWooOrders_ExecuteByNumber_searchesWhenTheNumberIsNotTheID(t *testing.T) {
	h := newOrdersHarness(nil)
	other := simpleWooOrder()
	other.ID, other.Number = 77, "CB-0077" // id 77 is another order
	h.wooClient.getOrderResult = ptrWooOrder(other)
	wanted := simpleWooOrder()
	wanted.ID, wanted.Number = 912, "77"
	near := simpleWooOrder()
	near.ID, near.Number = 913, "770"
	h.wooClient.searchResult = []integrationsDomain.WooOrder{near, wanted}
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A"}
	uc := h.newImportUseCase(t, 5)

	result, err := uc.ExecuteByNumber(context.Background(), byNumber("77", ""))

	require.NoError(t, err)
	assert.Equal(t, []string{"77"}, h.wooClient.searchCalled)
	assert.True(t, result.Created)
	require.Len(t, h.origins.recorded, 1)
	assert.Equal(t, "912", h.origins.recorded[0].ExternalOrderID, "only the order with exactly that number")
}

func TestImportWooOrders_ExecuteByNumber_importsNothingWithoutOneExactMatch(t *testing.T) {
	for name, found := range map[string][]integrationsDomain.WooOrder{
		"none":    nil,
		"similar": {{ID: 913, Number: "CB-1001"}},
		"two":     {{ID: 913, Number: "CB-1"}, {ID: 914, Number: "CB-1"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOrdersHarness(nil)
			h.wooClient.searchResult = found
			uc := h.newImportUseCase(t, 1)

			result, err := uc.ExecuteByNumber(context.Background(), byNumber("CB-1", ""))

			require.NoError(t, err)
			assert.True(t, result.NotFound)
			assert.Empty(t, h.wooClient.getOrderCalled, "a number that is not an id is never read as one")
			assert.Empty(t, h.salesOrderRepo.created)
		})
	}
}

func TestImportWooOrders_ExecuteByNumber_takesTheGivenIDOnlyWhenItsNumberMatches(t *testing.T) {
	h := newOrdersHarness(nil)
	wo := simpleWooOrder()
	wo.ID, wo.Number = 912, "CB-1"
	h.wooClient.getOrderResult = ptrWooOrder(wo)
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A"}
	uc := h.newImportUseCase(t, 5)

	result, err := uc.ExecuteByNumber(context.Background(), byNumber("CB-1", "912"))

	require.NoError(t, err)
	assert.Equal(t, []string{"912"}, h.wooClient.getOrderCalled)
	assert.Empty(t, h.wooClient.searchCalled)
	assert.True(t, result.Created)

	h = newOrdersHarness(nil)
	h.wooClient.getOrderResult = ptrWooOrder(wo)
	uc = h.newImportUseCase(t, 1)

	result, err = uc.ExecuteByNumber(context.Background(), byNumber("CB-2", "912"))

	require.NoError(t, err)
	assert.True(t, result.NotFound, "the id names another order")
	assert.Empty(t, h.wooClient.searchCalled)
	assert.Empty(t, h.salesOrderRepo.created)
}

func TestImportWooOrders_ExecuteByNumber_reportsAShopFailure(t *testing.T) {
	h := newOrdersHarness(nil)
	h.wooClient.getOrderErr = assert.AnError
	h.wooClient.searchErr = assert.AnError
	uc := h.newImportUseCase(t, 1)

	_, err := uc.ExecuteByNumber(context.Background(), byNumber("501", ""))

	require.ErrorIs(t, err, integrationsDomain.ErrWooRequestFailed)
	assert.Empty(t, h.salesOrderRepo.created)
}

// An order the shop answered with is imported whole, its stock included,
// also when the caller stops waiting (#384: the request may end first).
func TestImportWooOrders_ExecuteOne_finishesTheImportWhenTheCallerGivesUp(t *testing.T) {
	h := newOrdersHarness(nil)
	h.wooClient.getOrderResult = ptrWooOrder(simpleWooOrder())
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A"}
	ctx, cancel := context.WithCancel(context.Background())
	h.wooClient.afterGetOrder = cancel
	uc := h.newImportUseCase(t, 5)

	result, err := uc.ExecuteOne(ctx, appchannels.FetchWooOrderInput{
		ConnectionID: "conn-1", ExternalOrderID: "501", DefaultWarehouseID: "warehouse-1",
	})

	require.NoError(t, err)
	assert.Empty(t, result.Errors)
	assert.True(t, result.Created)
	require.Len(t, h.stock.calls, 1, "the stock of the order is still taken")
}
