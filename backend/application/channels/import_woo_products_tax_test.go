package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// A shop with the coded Dutch codes, plus a box-less 9% code and an OSS
// 9% code before them in its order.
func codedShop() []vat.Code {
	return append([]vat.Code{
		{ID: "old-standard", Name: "Standard", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{}, Active: true, Position: 0},
		{ID: "oss-bg-reduced", Key: "oss_bg_reduced", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{}, Active: true, Position: 1, Country: "BG"},
	}, dutchSalesCodes()...)
}

func TestImportWooProducts_taxClassesLinkToTheShopsCodedCodes(t *testing.T) {
	product := simpleWooProduct()
	product.TaxClass = "imposto-geral"
	h := newHarness([]integrationsDomain.WooProduct{product})
	h.vatCodes.codes = codedShop()
	h.wooClient.taxRates = []integrationsDomain.WooTaxRate{
		{ID: "1", Country: "NL", Rate: "9.0000", Class: "standard"},
		{ID: "2", Country: "NL", Rate: "21.0000", Class: "imposto-geral"},
		{ID: "3", Country: "NL", Rate: "0.0000", Class: "zero"},
		{ID: "4", Country: "NL", Rate: "0.0000", Class: "entrega"},
	}

	_, err := h.newImportUseCase(t, 5).Execute(context.Background(), appchannels.ImportWooProductsInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "wh-1", DefaultCurrency: "EUR",
	})

	require.NoError(t, err)
	assert.Empty(t, h.vatCodes.created, "no box-less code is added")
	links := map[string]string{}
	for _, l := range h.taxLinkRepo.links {
		links[l.ExternalSlug] = l.VATCodeID
	}
	assert.Equal(t, map[string]string{"standard": "sales-low", "imposto-geral": "sales-high", "zero": "sales-zero", "entrega": "sales-zero"}, links)
}

func TestImportWooProducts_aRateTheCodedShopLacksStaysUnlinked(t *testing.T) {
	product := simpleWooProduct()
	product.TaxClass = "belgian"
	h := newHarness([]integrationsDomain.WooProduct{product})
	h.vatCodes.codes = codedShop()
	h.wooClient.taxRates = []integrationsDomain.WooTaxRate{{ID: "1", Country: "NL", Rate: "6.0000", Class: "belgian"}}

	_, err := h.newImportUseCase(t, 5).Execute(context.Background(), appchannels.ImportWooProductsInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "wh-1", DefaultCurrency: "EUR",
	})

	require.NoError(t, err)
	assert.Empty(t, h.vatCodes.created, "a shop that reports VAT gets no code outside its return")
	assert.Empty(t, h.taxLinkRepo.links, "staff link it under Settings")
}

func TestImportWooProducts_aCodeItAddsIsNeverTheDefault(t *testing.T) {
	product := simpleWooProduct()
	product.TaxClass = "reduced-rate"
	h := newHarness([]integrationsDomain.WooProduct{product})
	h.vatCodes.codes = nil
	h.wooClient.taxRates = []integrationsDomain.WooTaxRate{{ID: "1", Country: "NL", Rate: "9.0000", Class: "reduced-rate"}}

	_, err := h.newImportUseCase(t, 5).Execute(context.Background(), appchannels.ImportWooProductsInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "wh-1", DefaultCurrency: "EUR",
	})

	require.NoError(t, err)
	require.Len(t, h.vatCodes.created, 1)
	assert.False(t, h.vatCodes.created[0].IsDefault)
}

// Woo calls its standard class "" on a product and "standard" in its rate
// table: the product still gets the standard class's code.
func TestImportWooProducts_aStandardClassProductGetsTheStandardCode(t *testing.T) {
	product := simpleWooProduct()
	product.TaxClass = ""
	h := newHarness([]integrationsDomain.WooProduct{product})
	h.vatCodes.codes = codedShop()
	h.wooClient.taxRates = []integrationsDomain.WooTaxRate{{ID: "1", Country: "NL", Rate: "9.0000", Class: "standard"}}

	_, err := h.newImportUseCase(t, 5).Execute(context.Background(), appchannels.ImportWooProductsInput{
		ConnectionID: "conn-1", DefaultWarehouseID: "wh-1", DefaultCurrency: "EUR",
	})

	require.NoError(t, err)
	require.Len(t, h.skuRepo.created, 1)
	require.NotNil(t, h.skuRepo.created[0].VATCodeID)
	assert.Equal(t, "sales-low", *h.skuRepo.created[0].VATCodeID)
}
