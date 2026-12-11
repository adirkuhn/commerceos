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

func TestImportWooOrders_shippingAndFeesAreLinesCodedByWhatWooCharged(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	linkWooClasses(h, map[string]string{"standard": "sales-high", "reduced-rate": "sales-low"})
	wo := simpleWooOrder()
	wo.LineItems = []integrationsDomain.WooOrderLineItem{
		{Name: "Cheese", Quantity: 1, Price: "20", Total: "20.00", TotalTax: "1.80", TaxClass: "reduced-rate"},
	}
	wo.ShippingTotal, wo.ShippingTax = "6.95", "0.63"
	wo.ShippingLines = []integrationsDomain.WooShippingLine{
		{MethodID: "flat_rate", MethodTitle: "PostNL", Total: "4.95", TotalTax: "0.45"},
		{MethodID: "flat_rate", MethodTitle: "Cooling", Total: "2.00", TotalTax: "0.18"},
	}
	wo.FeeLines = []integrationsDomain.WooFeeLine{
		{Name: "Ice pack", TaxClass: "reduced-rate", TaxStatus: "taxable", Total: "1.00", TotalTax: "0.09"},
		{Name: "Loyalty discount", TaxClass: "", TaxStatus: "taxable", Total: "-2.00", TotalTax: "-0.42"},
		{Name: "Nothing", Total: "0.00", TotalTax: "0.00"},
	}
	wo.TotalTax, wo.Total = "2.10", "29.10"

	lines := importOneWooOrder(t, h, wo)

	goods, charges := omsDomain.SplitLines(lines)
	require.Len(t, goods, 1)
	require.Len(t, charges, 4, "one line per shipping line and fee; a fee of nothing makes none")
	assert.Equal(t, omsDomain.LineKindShipping, charges[0].Kind)
	assert.Equal(t, "PostNL", charges[0].Name)
	assert.Equal(t, int64(495), charges[0].TotalMinorUnits)
	assert.Equal(t, int64(45), charges[0].TotalTaxMinorUnits)
	assert.False(t, charges[0].TotalIncludesTax, "Woo's amounts are without tax")
	assert.Equal(t, "sales-low", codeOf(t, charges[0]), "shipping by the rate charged")
	assert.Equal(t, "Cooling", charges[1].Name)
	assert.Equal(t, omsDomain.LineKindFee, charges[2].Kind)
	assert.Equal(t, "sales-low", codeOf(t, charges[2]), "the fee's tax class")
	assert.Equal(t, int64(-200), charges[3].TotalMinorUnits, "a discount fee stays negative")
	assert.Equal(t, int64(-42), charges[3].TotalTaxMinorUnits)
	assert.Equal(t, "sales-high", codeOf(t, charges[3]))
	assert.Empty(t, h.vatProblems.orders)

	order := h.salesOrderRepo.created[0]
	assert.Equal(t, int64(-100), order.FeeTotalMinorUnits, "the fees are kept on the order too")
	assert.Equal(t, "Ice pack, Loyalty discount", order.FeeLabel)
}

func TestImportWooOrders_shippingNoCodeFitsIsAPostingProblem(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	wo := simpleWooOrder()
	wo.ShippingTotal, wo.ShippingTax = "5.00", "0.80" // 16%
	wo.ShippingLines = []integrationsDomain.WooShippingLine{{MethodTitle: "PostNL", Total: "5.00", TotalTax: "0.80"}}

	lines := importOneWooOrder(t, h, wo)

	_, charges := omsDomain.SplitLines(lines)
	require.Len(t, charges, 1)
	assert.Nil(t, charges[0].VATCodeID)
	assert.Equal(t, []string{"sales-order-1"}, h.vatProblems.orders)
}

// untaxedShippingOrder is €20 of 9% cheese shipped for €5.45 at an
// explicit 0%.
func untaxedShippingOrder() integrationsDomain.WooOrder {
	wo := simpleWooOrder()
	wo.LineItems = []integrationsDomain.WooOrderLineItem{
		{Name: "Cheese", Quantity: 1, Price: "20", Total: "20.00", TotalTax: "1.80"},
	}
	wo.ShippingTotal, wo.ShippingTax = "5.45", "0.00"
	wo.ShippingLines = []integrationsDomain.WooShippingLine{{MethodID: "flat_rate", MethodTitle: "PostNL", Total: "5.45", TotalTax: "0.00"}}
	wo.TotalTax, wo.Total = "1.80", "27.25"
	return wo
}

func TestImportWooOrders_shippingAtZeroBesideTaxedGoodsTakesTheirVATOutOfItsAmount(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()

	lines := importOneWooOrder(t, h, untaxedShippingOrder())

	goods, charges := omsDomain.SplitLines(lines)
	require.Len(t, goods, 1)
	require.Len(t, charges, 1)
	assert.Equal(t, "PostNL", charges[0].Name)
	assert.Equal(t, "sales-low", codeOf(t, charges[0]))
	assert.Equal(t, int64(545), charges[0].TotalInclTax(), "the customer paid no more for it")
	assert.Equal(t, int64(45), charges[0].TotalTaxMinorUnits)
	assert.True(t, charges[0].TotalIncludesTax)
	order := h.salesOrderRepo.created[0]
	assert.Equal(t, int64(2725), order.TotalMinorUnits, "the order's total never changes")
	require.NotEmpty(t, h.salesOrderRepo.updateCalls)
	assert.Equal(t, int64(225), h.salesOrderRepo.updateCalls[0].Fields["tax_total_minor_units"], "its VAT grows by the shipping's")
	assert.Empty(t, h.vatProblems.orders)
}

func TestImportWooOrders_shippingAtZeroIsSplitOverMixedGoods(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	wo := untaxedShippingOrder()
	wo.LineItems = append(wo.LineItems, integrationsDomain.WooOrderLineItem{Name: "Wine", Quantity: 1, Price: "20", Total: "20.00", TotalTax: "4.20"})

	lines := importOneWooOrder(t, h, wo)

	_, charges := omsDomain.SplitLines(lines)
	require.Len(t, charges, 2)
	assert.Equal(t, "sales-low", codeOf(t, charges[0]))
	assert.Equal(t, "sales-high", codeOf(t, charges[1]))
	assert.Equal(t, int64(545), charges[0].TotalInclTax()+charges[1].TotalInclTax())
}

func TestImportWooOrders_shippingAtZeroBesideUntaxedGoodsStaysAtZero(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	wo := untaxedShippingOrder() // an export: nothing is taxed
	wo.LineItems[0].TotalTax = "0.00"
	wo.TotalTax, wo.Total = "0.00", "25.45"

	lines := importOneWooOrder(t, h, wo)

	_, charges := omsDomain.SplitLines(lines)
	require.Len(t, charges, 1)
	assert.Equal(t, "sales-zero", codeOf(t, charges[0]))
	assert.Zero(t, charges[0].TotalTaxMinorUnits)
	assert.False(t, charges[0].TotalIncludesTax)
}

func TestImportWooOrders_feesAtZeroBesideTaxedGoods(t *testing.T) {
	h := newOrdersHarness(nil)
	h.vatCodes.codes = dutchSalesCodes()
	linkWooClasses(h, map[string]string{"deposit": "sales-zero"})
	wo := untaxedShippingOrder()
	wo.ShippingTotal, wo.ShippingLines = "0.00", nil
	wo.FeeLines = []integrationsDomain.WooFeeLine{
		{Name: "Ice pack", TaxStatus: "none", Total: "1.09", TotalTax: "0.00"},
		{Name: "Bottle deposit", TaxClass: "deposit", Total: "0.25", TotalTax: "0.00"},
		{Name: "Gift card", TaxStatus: "none", Total: "-10.00", TotalTax: "0.00"},
	}

	lines := importOneWooOrder(t, h, wo)

	_, charges := omsDomain.SplitLines(lines)
	require.Len(t, charges, 3)
	assert.Equal(t, "sales-low", codeOf(t, charges[0]), "a fee follows the goods")
	assert.Equal(t, int64(9), charges[0].TotalTaxMinorUnits)
	assert.Equal(t, "sales-zero", codeOf(t, charges[1]), "its class is linked to a 0% code on purpose")
	assert.Zero(t, charges[1].TotalTaxMinorUnits)
	assert.Equal(t, "sales-zero", codeOf(t, charges[2]), "money taken off is no sale: a gift card carries no VAT")
	assert.Equal(t, int64(-1000), charges[2].TotalMinorUnits)
	assert.Zero(t, charges[2].TotalTaxMinorUnits)
}

func TestImportWooOrders_shopWithoutVATCodesKeepsShippingAsWooSentIt(t *testing.T) {
	h := newOrdersHarness(nil)

	lines := importOneWooOrder(t, h, untaxedShippingOrder())

	_, charges := omsDomain.SplitLines(lines)
	require.Len(t, charges, 1)
	assert.Nil(t, charges[0].VATCodeID)
	assert.Equal(t, int64(545), charges[0].TotalMinorUnits)
	assert.False(t, charges[0].TotalIncludesTax)
}
