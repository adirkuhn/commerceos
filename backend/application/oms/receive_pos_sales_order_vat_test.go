package oms_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func dutchSalesCodes() []vat.Code {
	return []vat.Code{
		{ID: "sales-high", Key: "sales_high", Kind: vat.Sales, RateBasisPoints: 2100, Boxes: []string{"1a"}, Active: true},
		{ID: "sales-low", Key: "sales_low", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true, IsDefault: true},
		{ID: "sales-zero", Key: "sales_zero", Kind: vat.Sales, RateBasisPoints: 0, Boxes: []string{"1e"}, Active: true},
	}
}

// receivePOSLines receives one POS sale of adhoc lines (no stock to move)
// and returns what was saved.
func receivePOSLines(t *testing.T, skus *stubSKURepo, problems *stubVATProblems, lines ...appoms.ReceivePOSSalesOrderLineItemInput) *stubSalesOrderLineItemRepo {
	t.Helper()
	lineItemRepo := &stubSalesOrderLineItemRepo{}
	codes := apptax.NewSalesLineCodes(&stubVATCodes{codes: dutchSalesCodes()}, nil, problems)
	uc := appoms.NewReceivePOSSalesOrderUseCase(newMockGormDBN(t, 1), &stubSalesOrderRepo{}, &stubOrigins{}, lineItemRepo,
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSalesOrderPaymentRepo{}, skus, &stubRecordMovement{}, &eventrecordtest.Outbox{}, codes)
	var total int64
	for _, l := range lines {
		total += l.TotalMinorUnits
	}
	_, err := uc.Execute(context.Background(), appoms.ReceivePOSSalesOrderInput{
		ExternalOrderID: "pos-1", WarehouseID: "warehouse-1", CurrencyCode: "EUR", OccurredAt: time.Now(),
		Status: "processing", TotalMinorUnits: total, LineItems: lines,
	})
	require.NoError(t, err)
	return lineItemRepo
}

func TestReceivePOSSalesOrder_lineGetsTheCodeOfTheRateCharged(t *testing.T) {
	lines := receivePOSLines(t, &stubSKURepo{}, &stubVATProblems{},
		// €0.44 + 9% sold at €0.49: the POS shows €0.05 tax, 11.4%.
		appoms.ReceivePOSSalesOrderLineItemInput{Name: "Bread roll", Quantity: 1, PriceMinorUnits: 49, TotalMinorUnits: 49, TotalTaxMinorUnits: 5},
		appoms.ReceivePOSSalesOrderLineItemInput{Name: "Wine", Quantity: 1, PriceMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210},
		appoms.ReceivePOSSalesOrderLineItemInput{Name: "Stamp", Quantity: 1, PriceMinorUnits: 100, TotalMinorUnits: 100},
	)

	require.Len(t, lines.created, 3)
	require.NotNil(t, lines.created[0].VATCodeID)
	assert.Equal(t, "sales-low", *lines.created[0].VATCodeID)
	assert.Equal(t, "sales-high", *lines.created[1].VATCodeID)
	assert.Equal(t, "sales-zero", *lines.created[2].VATCodeID)
}

func TestReceivePOSSalesOrder_zeroLineGetsTheProductsCodeElseTheDefault(t *testing.T) {
	high := "sales-high"
	skus := &stubSKURepo{byID: map[string]*pmsDomain.SKU{"sku-1": {ID: "sku-1", VATCodeID: &high}}}
	db := newMockGormDBN(t, 3) // order create, link, freezeCostAtSale
	lineItemRepo := &stubSalesOrderLineItemRepo{}
	codes := apptax.NewSalesLineCodes(&stubVATCodes{codes: dutchSalesCodes()}, nil, &stubVATProblems{})
	uc := appoms.NewReceivePOSSalesOrderUseCase(db, &stubSalesOrderRepo{}, &stubOrigins{}, lineItemRepo,
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSalesOrderPaymentRepo{}, skus, &stubRecordMovement{}, &eventrecordtest.Outbox{}, codes)
	_, err := uc.Execute(context.Background(), appoms.ReceivePOSSalesOrderInput{
		ExternalOrderID: "pos-1", WarehouseID: "warehouse-1", CurrencyCode: "EUR", OccurredAt: time.Now(),
		LineItems: []appoms.ReceivePOSSalesOrderLineItemInput{
			{SKUID: strPtr("sku-1"), Name: "Free sample", Quantity: 1},
			{Name: "Free bag", Quantity: 1},
		},
	})
	require.NoError(t, err)

	require.Len(t, lineItemRepo.created, 2)
	assert.Equal(t, "sales-high", *lineItemRepo.created[0].VATCodeID, "the product's code")
	assert.Equal(t, "sales-low", *lineItemRepo.created[1].VATCodeID, "the default")
}

func TestReceivePOSSalesOrder_aRateWithoutCodeRecordsAPostingProblem(t *testing.T) {
	problems := &stubVATProblems{}
	lines := receivePOSLines(t, &stubSKURepo{}, problems,
		appoms.ReceivePOSSalesOrderLineItemInput{Name: "Beer", Quantity: 1, PriceMinorUnits: 1190, TotalMinorUnits: 1190, TotalTaxMinorUnits: 190},
	)

	assert.Nil(t, lines.created[0].VATCodeID)
	assert.Equal(t, []string{"sales-order-1"}, problems.orders)
}

func TestReceivePOSSalesOrder_tillDiscountAndShippingAreLinesWithVAT(t *testing.T) {
	orders, lineItemRepo := &stubSalesOrderRepo{}, &stubSalesOrderLineItemRepo{}
	codes := apptax.NewSalesLineCodes(&stubVATCodes{codes: dutchSalesCodes()}, nil, &stubVATProblems{})
	uc := appoms.NewReceivePOSSalesOrderUseCase(newMockGormDBN(t, 1), orders, &stubOrigins{}, lineItemRepo,
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSalesOrderPaymentRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &eventrecordtest.Outbox{}, codes)

	// €21.80 of 9% goods, €2.18 off at the till, €5.45 shipping.
	_, err := uc.Execute(context.Background(), appoms.ReceivePOSSalesOrderInput{
		ExternalOrderID: "pos-2", WarehouseID: "warehouse-1", CurrencyCode: "EUR", OccurredAt: time.Now(), Status: "processing",
		DiscountTotalMinorUnits: 218, ShippingTotalMinorUnits: 545, TotalMinorUnits: 2507, TaxTotalMinorUnits: 180,
		LineItems: []appoms.ReceivePOSSalesOrderLineItemInput{
			{Name: "Cheese", Quantity: 1, PriceMinorUnits: 2180, SubtotalMinorUnits: 2180, TotalMinorUnits: 2180, TotalTaxMinorUnits: 180},
		},
	})

	require.NoError(t, err)
	require.Len(t, lineItemRepo.created, 2)
	cheese, shipping := lineItemRepo.created[0], lineItemRepo.created[1]
	assert.Equal(t, int64(1962), cheese.TotalMinorUnits)
	assert.Equal(t, int64(162), cheese.TotalTaxMinorUnits, "VAT on what was paid")
	assert.Equal(t, omsDomain.LineKindShipping, shipping.Kind)
	assert.Equal(t, "sales-low", *shipping.VATCodeID)
	assert.Equal(t, int64(545), shipping.TotalMinorUnits)
	assert.Equal(t, int64(45), shipping.TotalTaxMinorUnits)
	assert.Equal(t, int64(207), orders.created[0].TaxTotalMinorUnits)
	assert.Equal(t, int64(2507), orders.created[0].TotalMinorUnits, "what was paid stands")
}
