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

// bol.com sends no VAT: a line takes its product's code, else the default.
func TestImportBolOrders_lineGetsTheProductsCodeElseTheDefault(t *testing.T) {
	h := newBolOrdersHarness()
	h.vatCodes.codes = dutchSalesCodes()
	high := "sales-high"
	h.skuRepo.byBarcode["0630509892495"] = pmsDomain.SKU{ID: "sku-1", Barcode: "0630509892495", VATCodeID: &high}
	detail := simpleBolOrderDetail()
	detail.OrderItems = append(detail.OrderItems, integrationsDomain.BolOrderItem{OrderItemID: "item-2", EAN: "999", Title: "Unknown", Quantity: 1, UnitPriceMinorUnits: 500})
	h.bolClient.listOrdersFn = func(_ context.Context, page int, _ string) ([]integrationsDomain.BolOrder, error) {
		if page == 1 {
			return []integrationsDomain.BolOrder{simpleBolOrder()}, nil
		}
		return nil, nil
	}
	h.bolClient.getOrderFn = func(context.Context, string) (*integrationsDomain.BolOrder, error) { return detail, nil }

	result, err := h.newImportUseCase(t, 6).Execute(context.Background(), appchannels.ImportBolOrdersInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "warehouse-1", SkipStockMovements: true,
	})

	require.NoError(t, err)
	require.Equal(t, 1, result.Created)
	require.Len(t, h.lineItemRepo.created, 2)
	assert.Equal(t, "sales-high", codeOf(t, h.lineItemRepo.created[0]))
	assert.Equal(t, "sales-low", codeOf(t, h.lineItemRepo.created[1]))
	assert.Empty(t, h.vatProblems.orders)
}
