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
	taxDomain "github.com/adirkuhn/commerceos/domain/tax"
)

func linkWooClasses(h *ordersHarness, slugToCode map[string]string) {
	h.taxLinks.links = map[string]taxDomain.ExternalTaxClassLink{}
	for slug, code := range slugToCode {
		h.taxLinks.links["woocommerce|"+slug] = taxDomain.ExternalTaxClassLink{Provider: "woocommerce", ExternalSlug: slug, VATCodeID: code}
	}
}

func importOneWooOrder(t *testing.T, h *ordersHarness, wo integrationsDomain.WooOrder) []omsDomain.SalesOrderLineItem {
	t.Helper()
	h.wooClient.ordersByPage = map[int][]integrationsDomain.WooOrder{1: {wo}}
	result, err := h.newImportUseCase(t, 4).Execute(context.Background(), appchannels.ImportWooOrdersInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "warehouse-1", SkipStockMovements: true,
	})
	require.NoError(t, err)
	require.Empty(t, result.Errors)
	return h.lineItemRepo.created
}

func codeOf(t *testing.T, li omsDomain.SalesOrderLineItem) string {
	t.Helper()
	require.NotNil(t, li.VATCodeID, "line %q has a VAT code", li.Name)
	return *li.VATCodeID
}

func TestImportWooOrders_everyLineGetsItsTaxClassesCode(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	linkWooClasses(h, map[string]string{"standard": "sales-low", "imposto-geral": "sales-high", "zero": "sales-zero"})
	wo := simpleWooOrder()
	wo.LineItems = []integrationsDomain.WooOrderLineItem{
		// Woo sends "" for its standard class on an order line.
		{Name: "Cheese", Quantity: 1, Price: "10", Total: "10.00", TotalTax: "0.90", TaxClass: ""},
		{Name: "Wine", Quantity: 1, Price: "10", Total: "10.00", TotalTax: "2.10", TaxClass: "imposto-geral"},
		{Name: "Gift wrap", Quantity: 1, Price: "1", Total: "1.00", TotalTax: "0.00", TaxClass: "zero"},
	}

	lines := importOneWooOrder(t, h, wo)

	require.Len(t, lines, 3)
	assert.Equal(t, "sales-low", codeOf(t, lines[0]))
	assert.Equal(t, "sales-high", codeOf(t, lines[1]))
	assert.Equal(t, "sales-zero", codeOf(t, lines[2]))
	assert.Empty(t, h.vatProblems.orders)
}

func TestImportWooOrders_unmappedClassAt21PercentGetsSalesHigh(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	wo := simpleWooOrder()
	wo.LineItems = []integrationsDomain.WooOrderLineItem{
		{Name: "Wine", Quantity: 2, Price: "5", Total: "10.00", TotalTax: "2.10", TaxClass: "new-class"},
	}

	lines := importOneWooOrder(t, h, wo)

	assert.Equal(t, "sales-high", codeOf(t, lines[0]))
}

func TestImportWooOrders_productCodeLosesToTheRateCharged(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	low := "sales-low"
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A", VATCodeID: &low}
	wo := simpleWooOrder()
	wo.LineItems = []integrationsDomain.WooOrderLineItem{
		{SKU: "WID-A", Name: "Widget A", Quantity: 1, Price: "10", Total: "10.00", TotalTax: "2.10"},
	}

	lines := importOneWooOrder(t, h, wo)

	assert.Equal(t, "sales-high", codeOf(t, lines[0]), "21% was charged")
}

func TestImportWooOrders_zeroLineGetsTheProductsCodeElseTheDefault(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	high := "sales-high"
	h.skuRepo.byCode["WID-A"] = pmsDomain.SKU{ID: "sku-1", SKUCode: "WID-A", VATCodeID: &high}
	wo := simpleWooOrder()
	wo.LineItems = []integrationsDomain.WooOrderLineItem{
		{SKU: "WID-A", Name: "Widget A", Quantity: 1, Price: "0", Total: "0.00", TotalTax: "0.00"},
		{Name: "Free sample", Quantity: 1, Price: "0", Total: "0.00", TotalTax: "0.00"},
	}

	lines := importOneWooOrder(t, h, wo)

	assert.Equal(t, "sales-high", codeOf(t, lines[0]), "the product's code")
	assert.Equal(t, "sales-low", codeOf(t, lines[1]), "the default")
}

func TestImportWooOrders_aRateWithoutCodeRecordsAPostingProblem(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	wo := simpleWooOrder()
	wo.LineItems = []integrationsDomain.WooOrderLineItem{
		{Name: "Bier", Quantity: 1, Price: "10", Total: "10.00", TotalTax: "1.90"},
	}

	lines := importOneWooOrder(t, h, wo)

	assert.Nil(t, lines[0].VATCodeID)
	require.Len(t, h.salesOrderRepo.created, 1)
	assert.Equal(t, []string{h.salesOrderRepo.created[0].ID}, h.vatProblems.orders)
}
