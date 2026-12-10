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
)

func dutchVATCodes(problems *stubVATProblems) *apptax.SalesLineCodes {
	return apptax.NewSalesLineCodes(&stubVATCodes{codes: dutchSalesCodes()}, nil, problems)
}

// createManualLines creates one pending manual order and returns what was saved.
func createManualLines(t *testing.T, skus *stubSKURepo, problems *stubVATProblems, lines ...appoms.CreateSalesOrderLineItemInput) []omsDomain.SalesOrderLineItem {
	t.Helper()
	lineItemRepo := &stubSalesOrderLineItemRepo{}
	uc := appoms.NewCreateSalesOrderUseCase(newMockGormDBN(t, 1), &stubSalesOrderRepo{}, &stubOrigins{}, lineItemRepo,
		&stubSalesOrderLineItemStockMovementRepo{}, skus, &stubRecordMovement{}, &eventrecordtest.Outbox{}, dutchVATCodes(problems))
	_, err := uc.Execute(context.Background(), appoms.CreateSalesOrderInput{WarehouseID: "wh-1", OccurredAt: time.Now(), LineItems: lines})
	require.NoError(t, err)
	return lineItemRepo.created
}

func TestCreateSalesOrder_theCodeTheUserChoseWins(t *testing.T) {
	skus := &stubSKURepo{byID: map[string]*pmsDomain.SKU{"sku-1": {ID: "sku-1", VATCodeID: strPtr("sales-low")}}}

	// Charged at 9%, but the user picked 21%: theirs stands.
	lines := createManualLines(t, skus, &stubVATProblems{},
		appoms.CreateSalesOrderLineItemInput{SKUID: "sku-1", Name: "Bread", Quantity: 1, PriceMinorUnits: 109, TotalMinorUnits: 109, TotalTaxMinorUnits: 9, TotalIncludesTax: true, VATCodeID: strPtr("sales-high")})

	require.Len(t, lines, 1)
	require.NotNil(t, lines[0].VATCodeID)
	assert.Equal(t, "sales-high", *lines[0].VATCodeID)
}

func TestCreateSalesOrder_aLineWithoutAChosenCodeGetsTheRateCharged(t *testing.T) {
	// The product's code is 9%, but the line charged 21%.
	skus := &stubSKURepo{byID: map[string]*pmsDomain.SKU{"sku-1": {ID: "sku-1", VATCodeID: strPtr("sales-low")}}}

	lines := createManualLines(t, skus, &stubVATProblems{},
		appoms.CreateSalesOrderLineItemInput{SKUID: "sku-1", Name: "Wine", Quantity: 1, PriceMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true},
		appoms.CreateSalesOrderLineItemInput{FreeLine: true, Name: "Gift wrap", Quantity: 1, PriceMinorUnits: 100, TotalMinorUnits: 109, TotalTaxMinorUnits: 9})

	require.Len(t, lines, 2)
	require.NotNil(t, lines[0].VATCodeID)
	assert.Equal(t, "sales-high", *lines[0].VATCodeID)
	require.NotNil(t, lines[1].VATCodeID)
	assert.Equal(t, "sales-low", *lines[1].VATCodeID)
}

func TestCreateSalesOrder_aFreeOfChargeLineGetsTheProductsCodeElseTheDefault(t *testing.T) {
	skus := &stubSKURepo{byID: map[string]*pmsDomain.SKU{"sku-1": {ID: "sku-1", VATCodeID: strPtr("sales-high")}}}

	lines := createManualLines(t, skus, &stubVATProblems{},
		appoms.CreateSalesOrderLineItemInput{SKUID: "sku-1", Name: "Sample", Quantity: 1},
		appoms.CreateSalesOrderLineItemInput{FreeLine: true, Name: "Free note", Quantity: 1})

	require.Len(t, lines, 2)
	require.NotNil(t, lines[0].VATCodeID)
	assert.Equal(t, "sales-high", *lines[0].VATCodeID)
	require.NotNil(t, lines[1].VATCodeID)
	assert.Equal(t, "sales-low", *lines[1].VATCodeID, "the shop's default")
}

func TestCreateSalesOrder_aLineNoCodeFitsRecordsAPostingProblem(t *testing.T) {
	problems := &stubVATProblems{}

	// 50% tax: no code of the shop's charges that.
	lines := createManualLines(t, &stubSKURepo{}, problems,
		appoms.CreateSalesOrderLineItemInput{FreeLine: true, Name: "Odd", Quantity: 1, PriceMinorUnits: 150, TotalMinorUnits: 150, TotalTaxMinorUnits: 50, TotalIncludesTax: true})

	require.Len(t, lines, 1)
	assert.Nil(t, lines[0].VATCodeID)
	assert.Len(t, problems.orders, 1)
}

func TestCreateSalesOrder_everyLineFitsRecordsNoProblem(t *testing.T) {
	problems := &stubVATProblems{}

	createManualLines(t, &stubSKURepo{}, problems,
		appoms.CreateSalesOrderLineItemInput{FreeLine: true, Name: "Wine", Quantity: 1, PriceMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true})

	assert.Empty(t, problems.orders)
}

func TestEditSalesOrder_newLinesAreCodedTheSameWay(t *testing.T) {
	problems := &stubVATProblems{}
	f := newEditFixture(omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusPending, WarehouseID: "wh-1"})
	f.vatCodes = dutchVATCodes(problems)

	_, err := f.run(t, 2, editInput(
		appoms.CreateSalesOrderLineItemInput{FreeLine: true, Name: "Wine", Quantity: 1, PriceMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true},
		appoms.CreateSalesOrderLineItemInput{FreeLine: true, Name: "Chosen", Quantity: 1, PriceMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210, TotalIncludesTax: true, VATCodeID: strPtr("sales-zero")},
		appoms.CreateSalesOrderLineItemInput{FreeLine: true, Name: "Odd", Quantity: 1, PriceMinorUnits: 150, TotalMinorUnits: 150, TotalTaxMinorUnits: 50, TotalIncludesTax: true},
	))

	require.NoError(t, err)
	require.Len(t, f.lines.created, 6, "three goods, shipping at each of their codes")
	require.NotNil(t, f.lines.created[0].VATCodeID)
	assert.Equal(t, "sales-high", *f.lines.created[0].VATCodeID)
	assert.Equal(t, "sales-zero", *f.lines.created[1].VATCodeID)
	assert.Nil(t, f.lines.created[2].VATCodeID)
	assert.Equal(t, []string{"so-1"}, problems.orders)
}

func addLineWithCodes(t *testing.T, skuCode *string, pricer *stubLinePricer, problems *stubVATProblems) *omsDomain.SalesOrderLineItem {
	t.Helper()
	salesOrderRepo := &stubSalesOrderRepo{findByIDResult: &omsDomain.SalesOrder{ID: "order-1"}}
	skuRepo := &stubSKURepo{byID: map[string]*pmsDomain.SKU{"sku-1": {ID: "sku-1", VATCodeID: skuCode}}}
	uc := appoms.NewAddSalesOrderLineItemUseCase(newMockGormDB(t), salesOrderRepo, &stubSalesOrderLineItemRepo{}, skuRepo, pricer,
		&eventrecordtest.Outbox{}, dutchVATCodes(problems))
	li, err := uc.Execute(context.Background(), appoms.AddSalesOrderLineItemInput{SalesOrderID: "order-1", SKUID: "sku-1", Quantity: 1, PriceMinorUnits: 1210})
	require.NoError(t, err)
	return li
}

func TestAddSalesOrderLineItem_anAddedLineGetsTheRateCharged(t *testing.T) {
	// The product has no code; the shop priced it at 21%.
	li := addLineWithCodes(t, nil, &stubLinePricer{rate: 2100, includesTax: true}, &stubVATProblems{})

	require.NotNil(t, li.VATCodeID)
	assert.Equal(t, "sales-high", *li.VATCodeID)
}

func TestAddSalesOrderLineItem_anAddedLineNoCodeFitsRecordsAPostingProblem(t *testing.T) {
	problems := &stubVATProblems{}

	li := addLineWithCodes(t, nil, &stubLinePricer{rate: 5000, includesTax: true}, problems)

	assert.Nil(t, li.VATCodeID)
	assert.Equal(t, []string{"order-1"}, problems.orders)
}
