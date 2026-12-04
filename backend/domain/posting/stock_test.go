package posting_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
)

var stockAcc = posting.StockAccounts{Stock: "stock", GoodsReceived: "grni", CostOfSales: "cogs",
	StockDifferences: "diff", PriceDifferences: "price"}

func TestDayID_roundTrips(t *testing.T) {
	id := posting.DayID(time.Date(2026, 3, 9, 15, 4, 0, 0, time.UTC))
	assert.Equal(t, "20260309-0000-0000-0000-000000000000", id)
	d, err := posting.DayFromID(id)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC), d)
	_, err = posting.DayFromID("2c0f9e65-ca41-40f4-ad0a-f10f10e98709")
	assert.ErrorIs(t, err, posting.ErrNotADay)
}

func TestForStockDay_postsEachKindAgainstStock(t *testing.T) {
	p, err := posting.ForStockDay(day, []posting.Movement{
		{Kind: posting.MovedSold, Value: -1200, Known: true},
		{Kind: posting.MovedSold, Value: -300, Known: true},
		{Kind: posting.MovedRestocked, Value: 300, Known: true},
		{Kind: posting.MovedReceived, Value: 5000, Known: true},
		{Kind: posting.MovedOther, Value: -250, Known: true},
		{Kind: posting.MovedSold, Value: -999, Known: false},
	}, stockAcc, "en")
	require.NoError(t, err)
	assert.Equal(t, []got{
		{"stock", 3550, "", ""},
		{"cogs", 1200, "", ""},
		{"grni", -5000, "", ""},
		{"diff", 250, "", ""},
	}, flat(p))
	assert.Equal(t, "Stock movements 04-05-2026", p.Description)
	assert.Equal(t, day, p.Date)
}

func TestForStockDay_nothingOfValueMovedPostsNothing(t *testing.T) {
	p, err := posting.ForStockDay(day, []posting.Movement{{Kind: posting.MovedSold, Value: -10}}, posting.StockAccounts{}, "en")
	require.NoError(t, err)
	assert.Nil(t, p, "an unvalued movement posts nothing, even without the stock accounts")
}

func TestForStockDay_needsTheStockAccounts(t *testing.T) {
	_, err := posting.ForStockDay(day, []posting.Movement{{Kind: posting.MovedSold, Value: -10, Known: true}},
		posting.StockAccounts{Stock: "stock"}, "en")
	assert.ErrorIs(t, err, posting.ErrRoleMissing)
}

func TestStockAccountsFrom(t *testing.T) {
	a := posting.StockAccountsFrom([]ledger.Account{{ID: "s", Role: ledger.RoleStock}, {ID: "c", Role: ledger.RoleCostOfSales}, {ID: "d", Role: ledger.RoleDebtors}})
	assert.Equal(t, posting.StockAccounts{Stock: "s", CostOfSales: "c"}, a)
	assert.False(t, a.Complete())
	assert.True(t, stockAcc.Complete())
}

func TestForDocument_receiptClearsGoodsReceivedWithAPriceDifference(t *testing.T) {
	a := acc
	a.Stock = stockAcc
	p, err := posting.ForDocument(posting.Document{
		Reference: "F-80", Date: day, Currency: "EUR", SupplierID: ptr("sup"),
		Lines: []posting.DocLine{
			{Amount: 10000, RateBasisPoints: 900, VATCodeID: ptr("in-low"), LedgerAccountID: ptr("cogs")},
			{Amount: 2000, RateBasisPoints: 900, VATCodeID: ptr("in-low")},
			{Amount: 500, RateBasisPoints: 2100, VATCodeID: ptr("in-high"), LedgerAccountID: ptr("freight")},
		},
		Receipt: &posting.Receipt{Value: 11500, Goods: map[string]bool{"stock": true, "cogs": true}},
	}, "EUR", a)
	require.NoError(t, err)
	assert.Equal(t, []got{
		{"grni", 10000, "in-low", ""},
		{"grni", 2000, "in-low", ""},
		{"freight", 500, "in-high", ""},
		{"vat-in", 1080, "in-low", ""},
		{"vat-in", 105, "in-high", ""},
		{"grni", -500, "", ""},
		{"price", 500, "", ""},
		{"cred", -13685, "", "s:sup"},
	}, flat(p))
}

// One order, two deliveries, two invoices: each invoice clears its own
// delivery, so the 20.00 the first invoice charges over what its delivery
// came in at is a price difference on that invoice, and the second one has
// none.
func TestForDocument_eachInvoiceClearsItsOwnDelivery(t *testing.T) {
	a := acc
	a.Stock = stockAcc
	goods := map[string]bool{"stock": true}
	march, err := posting.ForDocument(posting.Document{
		Reference: "F-M", Date: day, Currency: "EUR",
		Lines:     []posting.DocLine{{Amount: 62000, RateBasisPoints: 0, LedgerAccountID: ptr("stock")}},
		Receipt:   posting.DeliveryReceipt(60000, true, goods),
	}, "EUR", a)
	require.NoError(t, err)
	assert.Equal(t, []got{{"grni", 62000, "", ""}, {"grni", -2000, "", ""}, {"price", 2000, "", ""}, {"cred", -62000, "", ""}}, flat(march))

	april, err := posting.ForDocument(posting.Document{
		Reference: "F-A", Date: day, Currency: "EUR",
		Lines:     []posting.DocLine{{Amount: 40000, RateBasisPoints: 0, LedgerAccountID: ptr("stock")}},
		Receipt:   posting.DeliveryReceipt(40000, true, goods),
	}, "EUR", a)
	require.NoError(t, err)
	assert.Equal(t, []got{{"grni", 40000, "", ""}, {"cred", -40000, "", ""}}, flat(april))
}

// A second invoice for a delivery another invoice already cleared finds
// nothing left on goods received: its goods are all price difference.
func TestForDocument_aLaterInvoiceForTheSameDeliveryIsAPriceDifference(t *testing.T) {
	a := acc
	a.Stock = stockAcc
	p, err := posting.ForDocument(posting.Document{
		Reference: "F-X", Date: day, Currency: "EUR",
		Lines:     []posting.DocLine{{Amount: 1500, RateBasisPoints: 0, LedgerAccountID: ptr("stock")}},
		Receipt:   posting.DeliveryReceipt(60000, false, map[string]bool{"stock": true}),
	}, "EUR", a)
	require.NoError(t, err)
	assert.Equal(t, []got{{"grni", 1500, "", ""}, {"grni", -1500, "", ""}, {"price", 1500, "", ""}, {"cred", -1500, "", ""}}, flat(p))
}

func TestForDocument_receiptNeedsTheStockAccounts(t *testing.T) {
	_, err := posting.ForDocument(posting.Document{
		Reference: "F-81", Date: day, Currency: "EUR",
		Lines:     []posting.DocLine{{Amount: 100, RateBasisPoints: 0}},
		Receipt:   &posting.Receipt{Value: 100},
	}, "EUR", acc)
	assert.ErrorIs(t, err, posting.ErrRoleMissing)
}

func TestForDocument_receiptAtInvoiceHasNoPriceDifference(t *testing.T) {
	a := acc
	a.Stock = stockAcc
	p, err := posting.ForDocument(posting.Document{
		Reference: "F-82", Date: day, Currency: "EUR",
		Lines:     []posting.DocLine{{Amount: 700, RateBasisPoints: 0, LedgerAccountID: ptr("stock")}},
		Receipt:   &posting.Receipt{Value: 999, AtInvoice: true, Goods: map[string]bool{"stock": true}},
	}, "EUR", a)
	require.NoError(t, err)
	assert.Equal(t, []got{{"grni", 700, "", ""}, {"cred", -700, "", ""}}, flat(p))
}
