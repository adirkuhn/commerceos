package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// A refund through WooCommerce names the order line it comes off by Woo's
// own line id, so the import keeps it on the line.
func TestImportWooOrders_keepsWoosOwnLineID(t *testing.T) {
	wo := simpleWooOrder()
	wo.LineItems[0].ID = 11
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A"}
	uc := h.newImportUseCase(t, 4)

	_, err := uc.Execute(context.Background(), appchannels.ImportWooOrdersInput{ConnectionID: "conn-1", DefaultWarehouseID: "warehouse-1"})

	require.NoError(t, err)
	require.Len(t, h.lineItemRepo.created, 1)
	assert.Equal(t, "11", h.lineItemRepo.created[0].ChannelLineID)
}

// A refund paid through WooCommerce comes back with the order's webhook
// and import: WooCommerce keeps the order "processing" (it has no
// partially-refunded status), its lines and total as sold, and lists the
// refund apart. The import neither undoes the order's partial refund, nor
// touches its lines, nor records the refund a second time: refunds are
// only ever read by the refund route (ReadRefunds), matched by our id.
func TestImportWooOrders_anOrderRefundedThroughCommerceOSKeepsItsStatusAndLines(t *testing.T) {
	wo := simpleWooOrder() // Woo: "processing", lines and total unchanged
	wo.LineItems[0].ID = 11
	h := newOrdersHarness(map[int][]integrationsDomain.WooOrder{1: {wo}})
	h.salesOrderRepo.byExternalID["501"] = omsDomain.SalesOrder{
		ID: "so-1", Status: omsDomain.SalesOrderStatusPartiallyRefunded,
		Billing: matchingBilling, Shipping: matchingShipping, ShippingMethod: matchingShippingMethod, ShippingMethodTitle: matchingShippingMethodTitle,
		CustomerID: strPtr("customer-1"),
	}
	uc := h.newImportUseCase(t, 4)

	for range 2 { // the webhook, then the next scheduled pass
		result, err := uc.Execute(context.Background(), appchannels.ImportWooOrdersInput{ConnectionID: "conn-1", DefaultWarehouseID: "warehouse-1"})
		require.NoError(t, err)
		assert.Equal(t, 1, result.Unchanged)
	}

	assert.Empty(t, h.updateOrder.calls, "the partial refund is kept: no status write")
	assert.Empty(t, h.salesOrderRepo.created, "no second order")
	assert.Empty(t, h.lineItemRepo.created, "no line added")
	assert.Empty(t, h.stock.calls, "no stock moved")
	assert.Empty(t, h.outbox.Subjects(), "no refund or other change recorded")
}
