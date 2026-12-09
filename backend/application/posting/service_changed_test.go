package posting_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/posting"
)

func TestSync_marksTheDocumentChecked(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)

	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))

	assert.True(t, f.index.checked["sales_invoice/inv-1"])
}

func TestSync_aDocumentThatCannotPostIsNotMarkedChecked(t *testing.T) {
	f := setUp(t)
	usd := issued("inv-1", 100)
	usd.Currency = "USD"
	f.docs.invoices["inv-1"] = usd

	_ = f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1")

	assert.False(t, f.index.checked["sales_invoice/inv-1"], "it stays a problem, so the next catch-up tries it again")
}

func TestSyncAll_changedSkipsDocumentsCheckedAndUntouchedSince(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	f.docs.invoices["inv-2"] = issued("inv-2", 20000)
	f.index.ids[posting.SalesInvoice] = []string{"inv-1", "inv-2"}
	_, err := f.svc.SyncAll(shopCtx(), true, posting.SalesInvoice)
	require.NoError(t, err)
	require.Len(t, f.books.auto(), 2)

	// inv-2 changes: its amount moves, and only it is looked at again.
	f.docs.invoices["inv-2"] = issued("inv-2", 25000)
	f.index.touched = map[string]bool{"sales_invoice/inv-2": true}
	f.index.checked["sales_invoice/inv-1"] = true
	_, err = f.svc.SyncAll(shopCtx(), true, posting.SalesInvoice)
	require.NoError(t, err)

	assert.Len(t, f.books.entries, 4, "inv-2 is reversed and posted again; inv-1 is left alone")
	assert.Equal(t, "inv-2", f.books.entries[3].Source.ID)
}

func TestSyncAll_changedLooksOnlyAtDepreciationMonthsOfChangedAssets(t *testing.T) {
	f, _ := setUpAssets(t)
	_, err := f.svc.SyncAll(shopCtx(), false, posting.AssetDepreciation)
	require.NoError(t, err)
	require.Len(t, f.books.entries, 4)
	for _, e := range f.books.entries {
		f.index.ids[posting.AssetDepreciation] = append(f.index.ids[posting.AssetDepreciation], e.Source.ID)
	}

	f.index.scans = nil
	_, err = f.svc.SyncAll(shopCtx(), true, posting.AssetDepreciation)
	require.NoError(t, err)

	assert.Len(t, f.books.entries, 4)
	assert.Equal(t, []string{"asset_depreciation true"}, f.index.scans, "the months due are narrowed to those changed")
}

func TestRunner_looksAtChangedDocumentsOnWeekdaysAndAtEverythingOnSundays(t *testing.T) {
	f := setUp(t)
	f.index.ids[posting.SalesInvoice] = nil

	require.NoError(t, f.svc.Runner().Run(shopCtx()))
	assert.Contains(t, f.index.scans, "sales_invoice true", "6 May 2026 is a Wednesday")

	f.index.scans = nil
	f.svc = postingapp.NewService(postingapp.Deps{
		DB: mockDB(t), Poster: f.books, Entries: f.books, Index: f.index, Chart: f.chart, Setups: f.chart, Settings: shop{},
		Invoices: f.docs, Documents: docReader{f.docs}, Bank: f.docs, Matches: f.docs, Stock: f.stock, Rates: f.rates, Outbox: f.outbox,
		Now: func() time.Time { return time.Date(2026, 5, 10, 3, 0, 0, 0, time.UTC) },
	})
	require.NoError(t, f.svc.Runner().Run(shopCtx()))
	assert.Contains(t, f.index.scans, "sales_invoice false")
}

func TestRequestCatchUp_asksForChangedDocumentsOrEverything(t *testing.T) {
	f := setUp(t)

	require.NoError(t, f.svc.RequestCatchUp(shopCtx(), false))
	require.NoError(t, f.svc.RequestCatchUp(shopCtx(), true))

	ev := f.outbox.Events
	require.Len(t, ev, 2)
	assert.Equal(t, false, ev[0].Data()["full"])
	assert.Equal(t, true, ev[1].Data()["full"])
}

// A document first posted after its VAT period was filed is booked on the
// first open day and keeps its own date, so the filed period's next
// correction shows it and the filed return stays as filed.
func TestSync_aLateDocumentInAFiledPeriodKeepsItsDate(t *testing.T) {
	f := setUp(t)
	lockTo := day.AddDate(0, 0, 2)
	f.books.lock = periods.Lock{VATTo: &lockTo}
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)

	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))

	require.Len(t, f.books.entries, 1)
	assert.Equal(t, lockTo.AddDate(0, 0, 1), f.books.entries[0].Date)
	assert.Equal(t, day, f.books.entries[0].DocumentDate)

	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	assert.Len(t, f.books.entries, 1, "the moved entry stands")
}

func TestSync_anOpenDocumentDateIsNotKept(t *testing.T) {
	f := setUp(t)
	f.docs.invoices["inv-1"] = issued("inv-1", 10000)
	require.NoError(t, f.svc.Sync(shopCtx(), posting.SalesInvoice, "inv-1"))
	assert.True(t, f.books.entries[0].DocumentDate.IsZero())
}
