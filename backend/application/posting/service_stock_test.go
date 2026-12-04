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
}

func (s *stockFake) From(context.Context) (*time.Time, error) { return s.from, nil }
func (s *stockFake) Movements(_ context.Context, d time.Time) ([]posting.Movement, error) {
	return s.moves[posting.DayID(d)], nil
}
func (s *stockFake) Receipt(context.Context, string, time.Time) (int64, bool, bool, error) {
	return s.value, s.received, s.only, nil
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
