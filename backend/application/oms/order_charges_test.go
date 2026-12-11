package oms_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// createManualOrder creates one pending manual order of in and returns
// the order and the lines saved.
func createManualOrder(t *testing.T, in appoms.CreateSalesOrderInput) (*appoms.CreateSalesOrderResult, *stubSalesOrderRepo, []omsDomain.SalesOrderLineItem) {
	t.Helper()
	orders, lines := &stubSalesOrderRepo{}, &stubSalesOrderLineItemRepo{}
	uc := appoms.NewCreateSalesOrderUseCase(newMockGormDBN(t, 1), orders, &stubOrigins{}, lines,
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &eventrecordtest.Outbox{}, dutchVATCodes(&stubVATProblems{}))
	in.WarehouseID, in.OccurredAt = "wh-1", time.Now()
	res, err := uc.Execute(context.Background(), in)
	require.NoError(t, err)
	return res, orders, lines.created
}

func freeLine(name string, total, tax int64, code string) appoms.CreateSalesOrderLineItemInput {
	return appoms.CreateSalesOrderLineItemInput{FreeLine: true, Name: name, Quantity: 1, PriceMinorUnits: total,
		SubtotalMinorUnits: total, SubtotalTaxMinorUnits: tax, TotalMinorUnits: total, TotalTaxMinorUnits: tax, TotalIncludesTax: true, VATCodeID: strPtr(code)}
}

func TestCreateSalesOrder_shippingFollowsTheGoodsVAT(t *testing.T) {
	// €30 of 9% goods and €12.10 of 21% goods (€30 + €10 net): shipping of
	// €4.95 incl. VAT is 3/4 at 9%, 1/4 at 21%.
	res, orders, _ := createManualOrder(t, appoms.CreateSalesOrderInput{
		LineItems: []appoms.CreateSalesOrderLineItemInput{
			freeLine("Bread", 3270, 270, "sales-low"),
			freeLine("Wine", 1210, 210, "sales-high"),
		},
		ShippingTotalMinorUnits: 495, ShippingMethodTitle: "PostNL", TotalMinorUnits: 4975, TaxTotalMinorUnits: 566,
	})

	require.Len(t, res.ChargeLines, 2)
	low, high := res.ChargeLines[0], res.ChargeLines[1]
	assert.Equal(t, omsDomain.LineKindShipping, low.Kind)
	assert.Equal(t, "PostNL", low.Name)
	assert.Equal(t, "sales-low", *low.VATCodeID)
	assert.Equal(t, int64(372), low.TotalMinorUnits, "the cent left over goes to the largest share")
	assert.Equal(t, int64(31), low.TotalTaxMinorUnits)
	assert.True(t, low.TotalIncludesTax, "priced like the goods")
	assert.Equal(t, "sales-high", *high.VATCodeID)
	assert.Equal(t, int64(123), high.TotalMinorUnits)
	assert.Equal(t, int64(21), high.TotalTaxMinorUnits)
	assert.Equal(t, int64(1), low.Quantity)

	saved := orders.created[0]
	assert.Equal(t, int64(270+210+31+21), saved.TaxTotalMinorUnits, "the order's VAT is its lines'")
	assert.Equal(t, int64(4975), saved.TotalMinorUnits, "the total stands")
	assert.Equal(t, int64(495), saved.ShippingTotalMinorUnits, "the old column says what the lines do")
}

func TestCreateSalesOrder_aChargeAtTheCodeChosen(t *testing.T) {
	res, _, _ := createManualOrder(t, appoms.CreateSalesOrderInput{
		LineItems: []appoms.CreateSalesOrderLineItemInput{freeLine("Bread", 1090, 90, "sales-low")},
		ChargeLines: []appoms.ChargeLineInput{
			{Kind: omsDomain.LineKindFee, Name: "Pallet", TotalMinorUnits: 1210, TotalIncludesTax: true, VATCodeID: strPtr("sales-high")},
			{Kind: omsDomain.LineKindShipping, TotalMinorUnits: 0, TotalIncludesTax: true},
		},
	})

	require.Len(t, res.ChargeLines, 1, "a charge of nothing makes no line")
	assert.Equal(t, "sales-high", *res.ChargeLines[0].VATCodeID)
	assert.Equal(t, int64(210), res.ChargeLines[0].TotalTaxMinorUnits)
	assert.Equal(t, "Pallet", res.ChargeLines[0].Name)
}

func TestCreateSalesOrder_aChargeIsShippingOrAFee(t *testing.T) {
	uc := appoms.NewCreateSalesOrderUseCase(newMockGormDB(t), &stubSalesOrderRepo{}, &stubOrigins{}, &stubSalesOrderLineItemRepo{},
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &eventrecordtest.Outbox{}, noVATCodes())

	_, err := uc.Execute(context.Background(), appoms.CreateSalesOrderInput{WarehouseID: "wh-1",
		LineItems:   []appoms.CreateSalesOrderLineItemInput{freeLine("Bread", 1090, 90, "sales-low")},
		ChargeLines: []appoms.ChargeLineInput{{Kind: omsDomain.LineKindFree, TotalMinorUnits: 100}}})

	assert.ErrorIs(t, err, omsDomain.ErrChargeKind)
}

func TestCreateSalesOrder_spreadsAnOrderDiscountOverTheGoods(t *testing.T) {
	// €10 off €40 of goods: €2.50 off the €10 line, €7.50 off the €30
	// one; VAT on what is left.
	res, orders, _ := createManualOrder(t, appoms.CreateSalesOrderInput{
		LineItems: []appoms.CreateSalesOrderLineItemInput{
			freeLine("Bread", 1000, 83, "sales-low"),
			freeLine("Wine", 3000, 521, "sales-high"),
		},
		DiscountTotalMinorUnits: 1000, TotalMinorUnits: 3000, TaxTotalMinorUnits: 604,
	})

	bread, wine := res.LineItems[0], res.LineItems[1]
	assert.Equal(t, int64(1000), bread.SubtotalMinorUnits, "the price before discount stays")
	assert.Equal(t, int64(750), bread.TotalMinorUnits)
	assert.Equal(t, int64(62), bread.TotalTaxMinorUnits)
	assert.Equal(t, int64(2250), wine.TotalMinorUnits)
	assert.Equal(t, int64(390), wine.TotalTaxMinorUnits)
	assert.Equal(t, int64(452), orders.created[0].TaxTotalMinorUnits)
	assert.Equal(t, int64(1000), orders.created[0].DiscountTotalMinorUnits)
}

func TestCreateSalesOrder_aDiscountTheLinesCarryIsNotTakenAgain(t *testing.T) {
	line := freeLine("Bread", 1000, 83, "sales-low")
	line.TotalMinorUnits, line.TotalTaxMinorUnits = 900, 74

	res, _, _ := createManualOrder(t, appoms.CreateSalesOrderInput{
		LineItems: []appoms.CreateSalesOrderLineItemInput{line}, DiscountTotalMinorUnits: 100,
	})

	assert.Equal(t, int64(900), res.LineItems[0].TotalMinorUnits)
}
