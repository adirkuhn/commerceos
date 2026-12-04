package posting_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
)

type stockFake struct {
	from     *time.Time
	moves    map[string][]posting.Movement
	value    int64
	received bool
	only     bool
	// deliveries is each delivery's received value; firstFor names the
	// document that is the first invoice of a delivery.
	deliveries map[string]int64
	firstFor   map[string]string
	asked      []string
}

func (s *stockFake) From(context.Context) (*time.Time, error) { return s.from, nil }
func (s *stockFake) Movements(_ context.Context, d time.Time) ([]posting.Movement, error) {
	return s.moves[posting.DayID(d)], nil
}
func (s *stockFake) Receipt(context.Context, string, time.Time) (int64, bool, bool, error) {
	return s.value, s.received, s.only, nil
}

func (s *stockFake) DeliveryReceipt(_ context.Context, deliveryID, documentID string, _ time.Time) (int64, bool, bool, error) {
	s.asked = append(s.asked, deliveryID)
	v, ok := s.deliveries[deliveryID]
	return v, ok, s.firstFor[deliveryID] == documentID, nil
}

func withStockAccounts(f *fixture) {
	for _, r := range ledger.StockRoles() {
		f.chart.accounts = append(f.chart.accounts, ledger.Account{ID: "id-" + string(r), Code: string(r), Role: r})
	}
}

func TestSync_stockDayPostsFromTheStartAndReversesWhenStopped(t *testing.T) {
	f := setUp(t)
	withStockAccounts(f)
	id := posting.DayID(day)
	f.stock.moves[id] = []posting.Movement{{Kind: posting.MovedSold, Value: -800, Known: true}}

	require.NoError(t, f.svc.Sync(shopCtx(), posting.StockDay, id))
	assert.Empty(t, f.books.entries, "off: the day posts nothing")

	later := day.AddDate(0, 0, 1)
	f.stock.from = &later
	require.NoError(t, f.svc.Sync(shopCtx(), posting.StockDay, id))
	assert.Empty(t, f.books.entries, "a day before the start posts nothing")

	f.stock.from = &day
	require.NoError(t, f.svc.Sync(shopCtx(), posting.StockDay, id))
	require.Len(t, f.books.entries, 1)
	e := f.books.entries[0]
	assert.Equal(t, "stock_day", e.Source.Type)
	assert.Equal(t, day, e.Date)
	assert.Equal(t, "id-stock", e.Lines[0].AccountID)
	assert.Equal(t, int64(-800), e.Lines[0].AmountMinor)
	assert.Equal(t, "id-cost_of_sales", e.Lines[1].AccountID)
	assert.Equal(t, int64(800), e.Lines[1].AmountMinor)

	f.stock.from = nil
	require.NoError(t, f.svc.Sync(shopCtx(), posting.StockDay, id))
	require.Len(t, f.books.entries, 2, "stopping reverses the day")
}

func TestSync_stockDayWithoutTheAccountsIsAProblem(t *testing.T) {
	f := setUp(t)
	id := posting.DayID(day)
	f.stock.from = &day
	f.stock.moves[id] = []posting.Movement{{Kind: posting.MovedOther, Value: -50, Known: true}}
	err := f.svc.Sync(shopCtx(), posting.StockDay, id)
	require.Error(t, err)
	require.Len(t, f.index.problems, 1)
	for _, p := range f.index.problems {
		assert.Equal(t, "POSTING_ROLE_ACCOUNT_MISSING", p.Code)
	}
}

func TestSync_purchaseInvoiceForReceivedGoodsClearsGoodsReceived(t *testing.T) {
	f := setUp(t)
	withStockAccounts(f)
	f.stock.from = &day
	f.stock.value, f.stock.received, f.stock.only = 9000, true, true
	d := day
	rec := "rec-1"
	f.docs.documents["doc-1"] = &incoming.Document{ID: "doc-1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked,
		Reference: "F-1", DocumentDate: &d, Currency: "EUR", ReceivingRecordID: &rec,
		Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 10000}}}

	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingDocument, "doc-1"))
	require.Len(t, f.books.entries, 1)
	byAccount := map[string]int64{}
	for _, l := range f.books.entries[0].Lines {
		byAccount[l.AccountID] += l.AmountMinor
	}
	assert.Equal(t, int64(9000), byAccount["id-goods_received"])
	assert.Equal(t, int64(1000), byAccount["id-price_differences"])
	assert.Equal(t, int64(-10000), byAccount["id-creditors"])
	assert.Zero(t, byAccount["id-suspense"])
}

// The March/April example: one order, two deliveries, an invoice each.
// The March invoice charges 20.00 more than its delivery came in at; that
// is its price difference, and the April invoice has none, whatever the
// order received in all.
func TestSync_eachInvoiceClearsItsOwnDelivery(t *testing.T) {
	f := setUp(t)
	withStockAccounts(f)
	f.stock.from = &day
	f.stock.value, f.stock.received, f.stock.only = 100000, true, false
	f.stock.deliveries = map[string]int64{"march": 60000, "april": 40000}
	f.stock.firstFor = map[string]string{"march": "doc-m", "april": "doc-a"}
	d := day
	rec1, rec2, march, april := "rec-1", "rec-2", "march", "april"
	f.docs.documents["doc-m"] = &incoming.Document{ID: "doc-m", Kind: incoming.PurchaseInvoice, Status: incoming.Booked,
		Reference: "F-M", DocumentDate: &d, Currency: "EUR", ReceivingRecordID: &rec1, DeliveryID: &march,
		Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 62000}}}
	f.docs.documents["doc-a"] = &incoming.Document{ID: "doc-a", Kind: incoming.PurchaseInvoice, Status: incoming.Booked,
		Reference: "F-A", DocumentDate: &d, Currency: "EUR", ReceivingRecordID: &rec2, DeliveryID: &april,
		Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 40000}}}

	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingDocument, "doc-m"))
	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingDocument, "doc-a"))

	require.Len(t, f.books.entries, 2)
	sums := func(i int) map[string]int64 {
		out := map[string]int64{}
		for _, l := range f.books.entries[i].Lines {
			out[l.AccountID] += l.AmountMinor
		}
		return out
	}
	m, a := sums(0), sums(1)
	assert.Equal(t, int64(60000), m["id-goods_received"])
	assert.Equal(t, int64(2000), m["id-price_differences"])
	assert.Equal(t, int64(40000), a["id-goods_received"])
	assert.Zero(t, a["id-price_differences"])
	assert.Equal(t, []string{"march", "april"}, f.stock.asked)
}

func TestSync_aSecondInvoiceForTheSameDeliveryIsAPriceDifference(t *testing.T) {
	f := setUp(t)
	withStockAccounts(f)
	f.stock.from = &day
	f.stock.deliveries = map[string]int64{"march": 60000}
	f.stock.firstFor = map[string]string{"march": "doc-first"}
	d := day
	rec, march := "rec-9", "march"
	f.docs.documents["doc-late"] = &incoming.Document{ID: "doc-late", Kind: incoming.PurchaseInvoice, Status: incoming.Booked,
		Reference: "F-L", DocumentDate: &d, Currency: "EUR", ReceivingRecordID: &rec, DeliveryID: &march,
		Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 1500}}}

	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingDocument, "doc-late"))
	sum := map[string]int64{}
	for _, l := range f.books.entries[0].Lines {
		sum[l.AccountID] += l.AmountMinor
	}
	assert.Zero(t, sum["id-goods_received"])
	assert.Equal(t, int64(1500), sum["id-price_differences"])
}

func TestSync_purchaseInvoiceBeforeTheStartBooksAsBefore(t *testing.T) {
	f := setUp(t)
	withStockAccounts(f)
	later := day.AddDate(0, 0, 1)
	f.stock.from = &later
	f.stock.value, f.stock.received, f.stock.only = 9000, true, true
	d := day
	rec := "rec-1"
	f.docs.documents["doc-1"] = &incoming.Document{ID: "doc-1", Kind: incoming.PurchaseInvoice, Status: incoming.Booked,
		Reference: "F-1", DocumentDate: &d, Currency: "EUR", ReceivingRecordID: &rec,
		Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 10000}}}
	require.NoError(t, f.svc.Sync(shopCtx(), posting.IncomingDocument, "doc-1"))
	assert.Equal(t, "id-suspense", f.books.entries[0].Lines[0].AccountID)
}
