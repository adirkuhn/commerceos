package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func runWooOrderImport(t *testing.T, h *ordersHarness) *appchannels.ImportOrdersResult {
	t.Helper()
	result, err := h.newImportUseCase(t, 4).Execute(context.Background(), appchannels.ImportWooOrdersInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "warehouse-1", SkipStockMovements: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.Errors)
	return result
}

func TestImportWooOrders_storesTheBuyersVATNumberFromTheOrderMeta(t *testing.T) {
	wo := simpleWooOrder()
	wo.MetaData = []integrationsDomain.WooMetaData{
		{Key: "is_vat_exempt", Value: "yes"},
		{Key: "_billing_vat_number", Value: "XX000000001"},
	}
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})

	runWooOrderImport(t, h)

	require.Len(t, h.salesOrderRepo.created, 1)
	order := h.salesOrderRepo.created[0]
	assert.Equal(t, "XX000000001", order.Billing.VATNumber)
	assert.Empty(t, order.Shipping.VATNumber, "the VAT number belongs to the billing details only")
}

func TestImportWooOrders_noVATMetaLeavesTheVATNumberEmpty(t *testing.T) {
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {simpleWooOrder()}})

	runWooOrderImport(t, h)

	require.Len(t, h.salesOrderRepo.created, 1)
	assert.Empty(t, h.salesOrderRepo.created[0].Billing.VATNumber)
}

func TestImportWooOrders_readsOnlyTheConnectionsOwnVATMetaKeys(t *testing.T) {
	wo := simpleWooOrder()
	wo.MetaData = []integrationsDomain.WooMetaData{
		{Key: "_billing_vat_number", Value: "XX000000001"},
		{Key: "_shop_vat_field", Value: "XX000000002"},
	}
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
	h.connRepo.conn.WooVATNumberMetaKeys = []string{"_shop_vat_field"}

	runWooOrderImport(t, h)

	require.Len(t, h.salesOrderRepo.created, 1)
	assert.Equal(t, "XX000000002", h.salesOrderRepo.created[0].Billing.VATNumber)
}

// An order imported before the VAT number was read gets it the next time
// the order is synced: the billing details re-sync as a whole.
func TestImportWooOrders_reSyncFillsTheVATNumberOfAnExistingOrder(t *testing.T) {
	wo := simpleWooOrder()
	wo.MetaData = []integrationsDomain.WooMetaData{{Key: "_vat_number", Value: "XX000000003"}}
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
	h.salesOrderRepo.byExternalID["501"] = omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusProcessing, CustomerID: strPtr("customer-1"),
		Billing: matchingBilling, Shipping: matchingShipping, ShippingMethod: matchingShippingMethod, ShippingMethodTitle: matchingShippingMethodTitle,
	}

	result := runWooOrderImport(t, h)

	assert.Equal(t, 1, result.Updated)
	require.Len(t, h.updateOrder.calls, 1)
	require.NotNil(t, h.updateOrder.calls[0].Billing)
	want := matchingBilling
	want.VATNumber = "XX000000003"
	assert.Equal(t, want, *h.updateOrder.calls[0].Billing)
	assert.Nil(t, h.updateOrder.calls[0].Shipping)
}
