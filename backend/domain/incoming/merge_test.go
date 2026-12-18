package incoming_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/periods"
)

func bookedDoc(id string, price int64, payments ...int64) incoming.Document {
	d := incoming.Document{ID: id, Kind: incoming.PurchaseInvoice, Status: incoming.Booked, SupplierID: str("sup-1"),
		Reference: "F-1", DocumentDate: &day, Currency: "EUR", Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: price}}}
	for _, p := range payments {
		d.Payments = append(d.Payments, incoming.Payment{AmountMinor: p, PaidOn: day})
	}
	return d
}

func TestCheckMerge(t *testing.T) {
	keep, drop := bookedDoc("k", 1000), bookedDoc("d", 1000, 1000)
	assert.NoError(t, incoming.CheckMerge(keep, drop, day), "the payment moves onto the one kept")
	assert.ErrorIs(t, incoming.CheckMerge(keep, keep, day), incoming.ErrMergeSame)

	partly := bookedDoc("k", 1000, 400)
	assert.NoError(t, incoming.CheckMerge(partly, bookedDoc("d", 1000, 600), day), "together they pay it")
	assert.ErrorIs(t, incoming.CheckMerge(bookedDoc("k", 1000, 1000), drop, day), incoming.ErrMergeOverpaid,
		"paid on both: never silently overpaid")

	dr := keep
	dr.Status = incoming.Draft
	assert.ErrorIs(t, incoming.CheckMerge(dr, drop, day), incoming.ErrMergePaymentsOnDraft)
	assert.NoError(t, incoming.CheckMerge(dr, bookedDoc("d", 1000), day), "nothing to move")

	cn := keep
	cn.Kind = incoming.CreditNote
	assert.ErrorIs(t, incoming.CheckMerge(cn, drop, day), incoming.ErrMergeKindsDiffer)
	usd := keep
	usd.Currency = "USD"
	assert.ErrorIs(t, incoming.CheckMerge(usd, drop, day), incoming.ErrMergeCurrencies)

	a, b := keep, bookedDoc("d", 1000)
	a.ReceivingRecordID, b.ReceivingRecordID = str("r1"), str("r2")
	assert.ErrorIs(t, incoming.CheckMerge(a, b, day), incoming.ErrMergeTwoOrders)
}

func TestCheckLocked(t *testing.T) {
	filed := day
	lock := periods.Lock{VATTo: &filed}
	drop := bookedDoc("d", 1000)
	assert.ErrorIs(t, incoming.CheckLocked(drop, nil, lock), incoming.ErrMergeLocked, "dated in a filed VAT period")
	later := day.AddDate(0, 1, 0)
	drop.DocumentDate = &later
	assert.NoError(t, incoming.CheckLocked(drop, []time.Time{later}, lock))
	assert.ErrorIs(t, incoming.CheckLocked(drop, []time.Time{later, day}, lock), incoming.ErrMergeLocked, "a payment booked in it")

	start := later
	before := periods.Lock{BooksFrom: &start}
	old := bookedDoc("d", 1000)
	assert.NoError(t, incoming.CheckLocked(old, nil, before), "before the books start and never posted: nothing in the books changes")
	assert.ErrorIs(t, incoming.CheckLocked(old, []time.Time{day}, before), incoming.ErrMergeLocked)
}

func TestMergedWith(t *testing.T) {
	now := day.Add(time.Hour)
	upload := incoming.Document{ID: "k", Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR"}
	imported := bookedDoc("d", 1210)
	imported.Notes = "from the import"
	due := day.AddDate(0, 0, 30)
	imported.DueDate = &due
	imported.Currency, imported.PricesIncludeTax = "USD", true

	got, changed := upload.MergedWith(imported, now)
	assert.True(t, changed)
	assert.Equal(t, "sup-1", *got.SupplierID)
	assert.Equal(t, "F-1", got.Reference)
	assert.Equal(t, day, *got.DocumentDate)
	assert.Equal(t, due, *got.DueDate)
	assert.Equal(t, "from the import", got.Notes)
	assert.Len(t, got.Lines, 1)
	assert.Equal(t, "USD", got.Currency, "lines come with their currency")
	assert.True(t, got.PricesIncludeTax)
	assert.Equal(t, incoming.Draft, got.Status)

	own := bookedDoc("k", 500)
	own.Status = incoming.Draft
	own.Reference = "MINE"
	got, _ = own.MergedWith(imported, now)
	assert.Equal(t, "MINE", got.Reference, "its own fields stay")
	assert.Equal(t, int64(500), got.Lines[0].UnitPriceMinor, "its own lines stay")
	assert.Equal(t, "EUR", got.Currency)

	booked := bookedDoc("k", 500)
	booked.SupplierID = nil
	got, changed = booked.MergedWith(imported, now)
	assert.True(t, changed)
	assert.Nil(t, got.SupplierID, "a booked document is fixed")
	assert.Equal(t, "from the import", got.Notes, "but its notes are filled")

	_, changed = bookedDoc("k", 500).MergedWith(bookedDoc("d", 500), now)
	assert.False(t, changed)
}

func TestCheckLocked_BeforeTheBooksStart(t *testing.T) {
	booksFrom := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	vatTo := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	lock := periods.Lock{BooksFrom: &booksFrom, VATTo: &vatTo}
	old := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	drop := bookedDoc("d", 1000)
	drop.DocumentDate = &old

	assert.NoError(t, incoming.CheckLocked(drop, nil, lock), "never in the books: nothing filed changes")

	inFiled := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	filed := drop
	filed.DocumentDate = &inFiled
	assert.ErrorIs(t, incoming.CheckLocked(filed, nil, lock), incoming.ErrMergeLocked, "dated in a filed VAT period")

	paidOn := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) // an open period
	assert.ErrorIs(t, incoming.CheckLocked(drop, []time.Time{paidOn}, lock), incoming.ErrMergeLocked, "a payment of it is in the books")
}

// A super admin's merge runs past row-level security: documents of two
// shops are refused as not found.
func TestCheckMerge_otherShop(t *testing.T) {
	keep, drop := bookedDoc("k", 1000), bookedDoc("d", 1000)
	keep.TenantID, drop.TenantID = "shop-1", "shop-2"
	assert.ErrorIs(t, incoming.CheckMerge(keep, drop, day), incoming.ErrNotFound)
}
