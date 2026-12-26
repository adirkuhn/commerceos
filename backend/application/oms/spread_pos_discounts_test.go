package oms_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type stubUnspreadPOSDiscounts struct {
	list   []omsDomain.UnspreadPOSDiscount
	find   map[string]*omsDomain.UnspreadPOSDiscount
	after  string
	locked []string
}

func (s *stubUnspreadPOSDiscounts) ListUnspreadPOSDiscounts(_ context.Context, afterID string, _ int64, _ int) ([]omsDomain.UnspreadPOSDiscount, error) {
	s.after = afterID
	return s.list, nil
}

func (s *stubUnspreadPOSDiscounts) FindUnspreadPOSDiscount(_ context.Context, id string, _ int64) (*omsDomain.UnspreadPOSDiscount, error) {
	if s.find != nil {
		return s.find[id], nil
	}
	for i := range s.list {
		if s.list[i].Order.ID == id {
			return &s.list[i], nil
		}
	}
	return nil, nil
}

func (s *stubUnspreadPOSDiscounts) Lock(_ context.Context, id string) error {
	s.locked = append(s.locked, id)
	return nil
}

type stubPOSDiscountLines struct {
	lines   map[string][]omsDomain.SalesOrderLineItem
	updates map[string]map[string]any
	err     error
}

func (s *stubPOSDiscountLines) ListAllBySalesOrders(_ context.Context, ids []string) (map[string][]omsDomain.SalesOrderLineItem, error) {
	out := map[string][]omsDomain.SalesOrderLineItem{}
	for _, id := range ids {
		out[id] = s.lines[id]
	}
	return out, nil
}

func (s *stubPOSDiscountLines) Update(_ context.Context, id string, fields map[string]any) error {
	if s.err != nil {
		return s.err
	}
	if s.updates == nil {
		s.updates = map[string]map[string]any{}
	}
	s.updates[id] = fields
	return nil
}

// tillLines are a till sale's two 9% lines, €10.90 and €21.80, their
// discount never taken off.
func tillLines(orderID string) []omsDomain.SalesOrderLineItem {
	low := "sales-low"
	return []omsDomain.SalesOrderLineItem{
		{ID: orderID + "-a", SalesOrderID: orderID, Kind: omsDomain.LineKindProduct, Name: "Cheese", Quantity: 1,
			SubtotalMinorUnits: 1090, TotalMinorUnits: 1090, TotalTaxMinorUnits: 90, TotalIncludesTax: true, VATCodeID: &low},
		{ID: orderID + "-b", SalesOrderID: orderID, Kind: omsDomain.LineKindProduct, Name: "Bread", Quantity: 1,
			SubtotalMinorUnits: 2180, TotalMinorUnits: 2180, TotalTaxMinorUnits: 180, TotalIncludesTax: true, VATCodeID: &low},
	}
}

// tillOrder: €32.70 of goods, €3.27 off at the till, €29.43 paid.
func tillOrder(id string) omsDomain.SalesOrder {
	return omsDomain.SalesOrder{ID: id, Number: "POS-" + id, CurrencyCode: "EUR", TotalMinorUnits: 2943, DiscountTotalMinorUnits: 327, TaxTotalMinorUnits: 243}
}

type spreadFixture struct {
	orders *stubUnspreadPOSDiscounts
	lines  *stubPOSDiscountLines
	outbox *eventrecordtest.Outbox
	uc     *appoms.SpreadPOSDiscountsUseCase
}

func newSpreadFixture(t *testing.T, txs int, orders ...omsDomain.UnspreadPOSDiscount) *spreadFixture {
	t.Helper()
	f := &spreadFixture{
		orders: &stubUnspreadPOSDiscounts{list: orders},
		lines:  &stubPOSDiscountLines{lines: map[string][]omsDomain.SalesOrderLineItem{}},
		outbox: &eventrecordtest.Outbox{},
	}
	for _, o := range orders {
		f.lines.lines[o.Order.ID] = tillLines(o.Order.ID)
	}
	codes := apptax.NewSalesLineCodes(&stubVATCodes{codes: dutchSalesCodes()}, nil, &stubVATProblems{})
	f.uc = appoms.NewSpreadPOSDiscountsUseCase(newMockGormDBN(t, txs), f.orders, f.lines, codes, f.outbox)
	return f
}

func TestSpreadPOSDiscounts_dryRunListsWhatWouldChangeAndWritesNothing(t *testing.T) {
	f := newSpreadFixture(t, 1, omsDomain.UnspreadPOSDiscount{Order: tillOrder("o1")})

	res, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{})

	require.NoError(t, err)
	assert.False(t, res.Applied)
	assert.Equal(t, 1, res.Processed)
	require.Len(t, res.Orders, 1)
	o := res.Orders[0]
	assert.Equal(t, appoms.POSDiscountRepairable, o.Status)
	assert.Equal(t, int64(3270), o.LinesBefore)
	assert.Equal(t, int64(2943), o.LinesAfter, "the lines now add up to what was paid")
	assert.Equal(t, []appoms.DiscountSpreadLine{
		{LineID: "o1-a", Name: "Cheese", TotalBefore: 1090, TotalAfter: 981, TotalTaxBefore: 90, TotalTaxAfter: 81, TotalIncludesTax: true},
		{LineID: "o1-b", Name: "Bread", TotalBefore: 2180, TotalAfter: 1962, TotalTaxBefore: 180, TotalTaxAfter: 162, TotalIncludesTax: true},
	}, o.Lines, "in proportion to the lines, VAT at their code's rate")
	assert.Empty(t, f.lines.updates)
	assert.Empty(t, f.orders.locked)
	assert.Empty(t, f.outbox.Events)
}

func TestSpreadPOSDiscounts_applyWritesTheLinesAndRecordsBeforeAndAfter(t *testing.T) {
	f := newSpreadFixture(t, 2, omsDomain.UnspreadPOSDiscount{Order: tillOrder("o1")})

	res, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{Apply: true})

	require.NoError(t, err)
	assert.True(t, res.Applied)
	require.Len(t, res.Orders, 1)
	assert.Equal(t, appoms.POSDiscountRepaired, res.Orders[0].Status)
	assert.Equal(t, []string{"o1"}, f.orders.locked)
	assert.Equal(t, map[string]map[string]any{
		"o1-a": {"total_minor_units": int64(981), "total_tax_minor_units": int64(81)},
		"o1-b": {"total_minor_units": int64(1962), "total_tax_minor_units": int64(162)},
	}, f.lines.updates, "only the lines' amounts: the order's total and VAT total stay")
	assert.Equal(t, []string{"oms.sales_order_line_item.updated", "oms.sales_order_line_item.updated", "oms.sales_order.discount_spread"}, f.outbox.Subjects())
	assert.Equal(t, map[string][2]any{"total_minor_units": {float64(1090), float64(981)}, "total_tax_minor_units": {float64(90), float64(81)}},
		f.outbox.Events[0].Changes())
}

func TestSpreadPOSDiscounts_invoicedPostedAndStillOffOrdersAreLeftAloneAndListedApart(t *testing.T) {
	stillOff := tillOrder("o3")
	stillOff.TotalMinorUnits = 2000 // an item is missing too: the spread would not make it add up
	f := newSpreadFixture(t, 2,
		omsDomain.UnspreadPOSDiscount{Order: tillOrder("o1"), Invoiced: true},
		omsDomain.UnspreadPOSDiscount{Order: tillOrder("o2"), Invoiced: true, Posted: true},
		omsDomain.UnspreadPOSDiscount{Order: stillOff},
	)

	res, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{Apply: true})

	require.NoError(t, err)
	assert.Empty(t, res.Orders)
	require.Len(t, res.Skipped, 3)
	assert.Equal(t, appoms.POSDiscountInvoiced, res.Skipped[0].Status)
	assert.Equal(t, appoms.POSDiscountPosted, res.Skipped[1].Status)
	assert.Equal(t, appoms.POSDiscountStillOff, res.Skipped[2].Status)
	assert.Empty(t, f.lines.updates)
	assert.Empty(t, f.outbox.Events)
}

func TestSpreadPOSDiscounts_anOrderAnotherRunSpreadIsLeftOut(t *testing.T) {
	f := newSpreadFixture(t, 2, omsDomain.UnspreadPOSDiscount{Order: tillOrder("o1")})
	f.orders.find = map[string]*omsDomain.UnspreadPOSDiscount{} // adds up once locked

	res, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{Apply: true})

	require.NoError(t, err)
	assert.Empty(t, res.Orders)
	assert.Empty(t, res.Skipped)
	assert.Empty(t, f.lines.updates)
}

func TestSpreadPOSDiscounts_aLineCarryingPartOfTheDiscountGetsOnlyTheRest(t *testing.T) {
	f := newSpreadFixture(t, 1, omsDomain.UnspreadPOSDiscount{Order: tillOrder("o1")})
	ls := f.lines.lines["o1"]
	ls[1].TotalMinorUnits, ls[1].TotalTaxMinorUnits = 1962, 162 // its 10% already off

	res, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{})

	require.NoError(t, err)
	require.Len(t, res.Orders, 1)
	assert.Equal(t, int64(2943), res.Orders[0].LinesAfter)
}

func TestSpreadPOSDiscounts_oneFailingOrderDoesNotStopTheBatch(t *testing.T) {
	f := newSpreadFixture(t, 2, omsDomain.UnspreadPOSDiscount{Order: tillOrder("o1")})
	f.lines.err = errors.New("boom")

	res, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{Apply: true})

	require.NoError(t, err)
	assert.Equal(t, []string{"order POS-o1: boom"}, res.Errors)
}

func TestSpreadPOSDiscounts_aCursorThatIsNoOrderIsRefused(t *testing.T) {
	f := newSpreadFixture(t, 0)
	_, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{Cursor: "nope"})
	assert.ErrorIs(t, err, appoms.ErrInvalidOrderCursor)
}

// A till sale with a discount, received now, adds up: its lines carry
// the discount (issue #32's check that new sales are right).
func TestReceivePOSSalesOrder_aSaleWithATillDiscountAddsUp(t *testing.T) {
	lineItemRepo := &stubSalesOrderLineItemRepo{}
	codes := apptax.NewSalesLineCodes(&stubVATCodes{codes: dutchSalesCodes()}, nil, &stubVATProblems{})
	uc := appoms.NewReceivePOSSalesOrderUseCase(newMockGormDBN(t, 1), &stubSalesOrderRepo{}, &stubOrigins{}, lineItemRepo,
		&stubSalesOrderLineItemStockMovementRepo{}, &stubSalesOrderPaymentRepo{}, &stubSKURepo{}, &stubRecordMovement{}, &eventrecordtest.Outbox{}, codes)

	// Three lines at 9% and 21%, €1.01 off: shares that do not divide evenly.
	_, err := uc.Execute(context.Background(), appoms.ReceivePOSSalesOrderInput{
		ExternalOrderID: "pos-3", WarehouseID: "warehouse-1", CurrencyCode: "EUR", OccurredAt: time.Now(), Status: "processing",
		DiscountTotalMinorUnits: 101, TotalMinorUnits: 333 + 1210 + 777 - 101,
		LineItems: []appoms.ReceivePOSSalesOrderLineItemInput{
			{Name: "Apples", Quantity: 1, PriceMinorUnits: 333, SubtotalMinorUnits: 333, TotalMinorUnits: 333, TotalTaxMinorUnits: 27},
			{Name: "Wine", Quantity: 1, PriceMinorUnits: 1210, SubtotalMinorUnits: 1210, TotalMinorUnits: 1210, TotalTaxMinorUnits: 210},
			{Name: "Pears", Quantity: 1, PriceMinorUnits: 777, SubtotalMinorUnits: 777, TotalMinorUnits: 777, TotalTaxMinorUnits: 64},
		},
	})

	require.NoError(t, err)
	var lines int64
	for _, l := range lineItemRepo.created {
		lines += l.TotalInclTax()
	}
	assert.Equal(t, int64(333+1210+777-101), lines)
}

// Two runs overlap: the second lists an order, the first spreads its
// discount, then the second reads its lines. It adds up now, so it is
// left out, not called still off.
func TestSpreadPOSDiscounts_anOrderSpreadAfterTheBatchWasListedIsLeftOut(t *testing.T) {
	f := newSpreadFixture(t, 1, omsDomain.UnspreadPOSDiscount{Order: tillOrder("o1")})
	ls := f.lines.lines["o1"]
	ls[0].TotalMinorUnits, ls[0].TotalTaxMinorUnits = 981, 81
	ls[1].TotalMinorUnits, ls[1].TotalTaxMinorUnits = 1962, 162

	res, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{Apply: true})

	require.NoError(t, err)
	assert.Equal(t, 1, res.Processed)
	assert.Empty(t, res.Orders)
	assert.Empty(t, res.Skipped)
	assert.Empty(t, f.lines.updates)
}

// The batch's order row was read before another run spread it, its lines
// after: under its lock the order reads as spread and is left out, not
// called still off.
func TestSpreadPOSDiscounts_aStillOffReadingIsCheckedAgainUnderTheLock(t *testing.T) {
	f := newSpreadFixture(t, 2, omsDomain.UnspreadPOSDiscount{Order: tillOrder("o1")})
	ls := f.lines.lines["o1"]
	ls[0].TotalMinorUnits = 981                                 // half spread when the batch read it
	f.orders.find = map[string]*omsDomain.UnspreadPOSDiscount{} // adds up once locked

	res, err := f.uc.Execute(context.Background(), appoms.SpreadPOSDiscountsInput{Apply: true})

	require.NoError(t, err)
	assert.Equal(t, []string{"o1"}, f.orders.locked)
	assert.Empty(t, res.Orders)
	assert.Empty(t, res.Skipped)
}
