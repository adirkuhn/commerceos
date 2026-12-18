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
	)

	require.Len(t, lines.created, 2)
	require.NotNil(t, lines.created[0].VATCodeID)
	assert.Equal(t, "sales-low", *lines.created[0].VATCodeID)
	assert.Equal(t, "sales-high", *lines.created[1].VATCodeID)
}

// receiveUntaxedPOSSale receives one till sale whose lines carry no VAT,
// with the SKUs given, and returns the saved order, lines and activities.
func receiveUntaxedPOSSale(t *testing.T, skus map[string]*pmsDomain.SKU, lines ...appoms.ReceivePOSSalesOrderLineItemInput) (omsDomain.SalesOrder, []omsDomain.SalesOrderLineItem, []omsDomain.SalesOrderActivity) {
	t.Helper()
	orders, lineItemRepo, activities := &stubSalesOrderRepo{}, &stubSalesOrderLineItemRepo{}, &stubSalesOrderActivityRepo{}
	codes := apptax.NewSalesLineCodes(&stubVATCodes{codes: dutchSalesCodes()}, nil, &stubVATProblems{})
	uc := appoms.NewReceivePOSSalesOrderUseCase(newMockGormDBN(t, 1), orders, &stubOrigins{}, lineItemRepo,
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSalesOrderPaymentRepo{}, &stubSKURepo{byID: skus}, &stubRecordMovement{}, &eventrecordtest.Outbox{}, codes).
		WithActivities(activities)
	var total int64
	for _, l := range lines {
		total += l.TotalMinorUnits
	}
	_, err := uc.Execute(context.Background(), appoms.ReceivePOSSalesOrderInput{
		ExternalOrderID: "pos-1", WarehouseID: "warehouse-1", CurrencyCode: "EUR", OccurredAt: time.Now(),
		// pending: no stock moves, so the SKUs need no movements.
		Status: "pending", TotalMinorUnits: total, LineItems: lines,
	})
	require.NoError(t, err)
	require.Len(t, orders.created, 1)
	return orders.created[0], lineItemRepo.created, activities.created
}

func TestReceivePOSSalesOrder_untaxedLineTakesTheProductsCode(t *testing.T) {
	low := "sales-low"
	order, lines, activities := receiveUntaxedPOSSale(t, map[string]*pmsDomain.SKU{"sku-1": {ID: "sku-1", VATCodeID: &low}},
		appoms.ReceivePOSSalesOrderLineItemInput{SKUID: strPtr("sku-1"), Name: "Tea", Quantity: 1, PriceMinorUnits: 299, SubtotalMinorUnits: 299, TotalMinorUnits: 299})

	require.Len(t, lines, 1)
	assert.Equal(t, "sales-low", *lines[0].VATCodeID)
	assert.Equal(t, int64(299), lines[0].TotalMinorUnits, "what was paid stands")
	assert.Equal(t, int64(25), lines[0].TotalTaxMinorUnits, "9% taken out of €2.99")
	assert.Equal(t, int64(25), order.TaxTotalMinorUnits)
	assert.Equal(t, int64(299), order.TotalMinorUnits)
	require.Len(t, activities, 1, "the shop sees the till charged no VAT")
	assert.Equal(t, omsDomain.ActivityTypeUntaxedLinesTaxed, activities[0].ActivityType)
	assert.Equal(t, omsDomain.SystemUserID, activities[0].UserID)
	assert.JSONEq(t, `{"lines":1}`, string(activities[0].Metadata))
}

func TestReceivePOSSalesOrder_untaxedLineWithoutProductCodeTakesTheDefault(t *testing.T) {
	order, lines, activities := receiveUntaxedPOSSale(t, map[string]*pmsDomain.SKU{"sku-1": {ID: "sku-1"}},
		appoms.ReceivePOSSalesOrderLineItemInput{SKUID: strPtr("sku-1"), Name: "Tea", Quantity: 1, PriceMinorUnits: 299, SubtotalMinorUnits: 299, TotalMinorUnits: 299},
		appoms.ReceivePOSSalesOrderLineItemInput{Name: "Bag", Quantity: 1, PriceMinorUnits: 50, SubtotalMinorUnits: 50, TotalMinorUnits: 50})

	require.Len(t, lines, 2)
	for _, l := range lines {
		assert.Equal(t, "sales-low", *l.VATCodeID, l.Name+": the shop's default")
	}
	assert.Equal(t, int64(25), lines[0].TotalTaxMinorUnits)
	assert.Equal(t, int64(4), lines[1].TotalTaxMinorUnits, "9% taken out of €0.50")
	assert.Equal(t, int64(29), order.TaxTotalMinorUnits)
	require.Len(t, activities, 1)
	assert.JSONEq(t, `{"lines":2}`, string(activities[0].Metadata))
}

func TestReceivePOSSalesOrder_untaxedLineOfAZeroRatedProductStaysZero(t *testing.T) {
	zero := "sales-zero"
	order, lines, activities := receiveUntaxedPOSSale(t, map[string]*pmsDomain.SKU{"sku-1": {ID: "sku-1", VATCodeID: &zero}},
		appoms.ReceivePOSSalesOrderLineItemInput{SKUID: strPtr("sku-1"), Name: "Stamp", Quantity: 1, PriceMinorUnits: 100, SubtotalMinorUnits: 100, TotalMinorUnits: 100})

	assert.Equal(t, "sales-zero", *lines[0].VATCodeID, "coded 0% on the product: a choice")
	assert.Zero(t, lines[0].TotalTaxMinorUnits)
	assert.Zero(t, order.TaxTotalMinorUnits)
	assert.Empty(t, activities, "nothing to tell")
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

// A taxed till line keeps its product's own code when the till charged
// that code's rate: of two codes at 9%, the SKU's, not the shop's
// default. Only a rate the product's code does not charge picks another
// code, by the rate (what was charged stands).
func TestReceivePOSSalesOrder_taxedLineKeepsTheProductsCodeAtTheRateCharged(t *testing.T) {
	codes := append(dutchSalesCodes(),
		vat.Code{ID: "sales-low-books", Key: "sales_low_books", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true})
	books, high := "sales-low-books", "sales-high"
	lineItemRepo := &stubSalesOrderLineItemRepo{}
	uc := appoms.NewReceivePOSSalesOrderUseCase(newMockGormDBN(t, 1), &stubSalesOrderRepo{}, &stubOrigins{}, lineItemRepo,
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSalesOrderPaymentRepo{},
		&stubSKURepo{byID: map[string]*pmsDomain.SKU{"sku-book": {ID: "sku-book", VATCodeID: &books}, "sku-wine": {ID: "sku-wine", VATCodeID: &high}}},
		&stubRecordMovement{}, &eventrecordtest.Outbox{}, apptax.NewSalesLineCodes(&stubVATCodes{codes: codes}, nil, &stubVATProblems{}))

	_, err := uc.Execute(context.Background(), appoms.ReceivePOSSalesOrderInput{
		ExternalOrderID: "pos-1", WarehouseID: "warehouse-1", CurrencyCode: "EUR", OccurredAt: time.Now(), Status: "pending", TotalMinorUnits: 200 + 109,
		LineItems: []appoms.ReceivePOSSalesOrderLineItemInput{
			// 2 × €1.00 incl. 9%: €0.18 VAT, 9.9% of the net by the amounts.
			{SKUID: strPtr("sku-book"), Name: "Book", Quantity: 2, PriceMinorUnits: 100, SubtotalMinorUnits: 200, TotalMinorUnits: 200, TotalTaxMinorUnits: 18},
			// Coded 21%, the till charged 9%.
			{SKUID: strPtr("sku-wine"), Name: "Wine", Quantity: 1, PriceMinorUnits: 109, SubtotalMinorUnits: 109, TotalMinorUnits: 109, TotalTaxMinorUnits: 9},
		},
	})

	require.NoError(t, err)
	require.Len(t, lineItemRepo.created, 2)
	assert.Equal(t, "sales-low-books", *lineItemRepo.created[0].VATCodeID, "the product's code: it charges what the till did")
	assert.Equal(t, "sales-low", *lineItemRepo.created[1].VATCodeID, "the code of the rate charged")
	assert.Equal(t, int64(9), lineItemRepo.created[1].TotalTaxMinorUnits, "what was charged stands")
}
