package invoices

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/periods"
)

func issued(id string, price int64, paid ...int64) Invoice {
	inv := Invoice{ID: id, Number: id, Status: Issued, Currency: "EUR", IssueDate: ptr(dd), DueDate: ptr(dd.AddDate(0, 0, 14)),
		Lines: []Line{{QuantityMilli: 1000, UnitPriceMinor: price}}}
	for _, p := range paid {
		inv.Payments = append(inv.Payments, Payment{AmountMinor: p, PaidOn: dd})
	}
	return inv
}

func ext(inv Invoice) Invoice { inv.External = true; return inv }

func draft(id string) Invoice {
	return Invoice{ID: id, Status: Draft, Currency: "EUR", Lines: []Line{{QuantityMilli: 1000, UnitPriceMinor: 1000}}}
}

func reopened(inv Invoice) Invoice { inv.Reopen(dd); return inv }

func TestCheckMerge(t *testing.T) {
	today := dd.AddDate(0, 1, 0)
	c1, c2, o1, o2 := "c1", "c2", "o1", "o2"
	withCustomer := func(inv Invoice, c string) Invoice { inv.CustomerID = &c; return inv }
	withOrder := func(inv Invoice, o string) Invoice { inv.SalesOrderID = &o; return inv }
	credit := func(inv Invoice) Invoice { inv.CreditsInvoiceID = ptr("x"); return inv }
	usd := func(inv Invoice) Invoice { inv.Currency = "USD"; return inv }
	tests := map[string]struct {
		keep, drop Invoice
		want       error
	}{
		"draft into issued":                 {issued("a", 1000), draft("b"), nil},
		"draft into draft":                  {draft("a"), draft("b"), nil},
		"paid external into issued":         {issued("a", 1000), ext(issued("b", 1000, 1000)), nil},
		"both paid in part":                 {issued("a", 1000, 400), ext(issued("b", 1000, 600)), nil},
		"same":                              {draft("a"), draft("a"), ErrMergeSame},
		"issued here is never removed":      {ext(issued("a", 1000)), issued("b", 1000), ErrMergeIssued},
		"both issued here":                  {issued("a", 1000), issued("b", 1000), ErrMergeIssued},
		"a reopened draft keeps its number": {issued("a", 1000), reopened(issued("b", 1000)), ErrNumberKept},
		"issued into a draft":               {draft("a"), ext(issued("b", 1000)), ErrMergeKeepDraft},
		"invoice and credit note":           {issued("a", 1000), credit(draft("b")), ErrMergeKindsDiffer},
		"two customers":                     {withCustomer(issued("a", 1000), c1), withCustomer(draft("b"), c2), ErrMergeCustomers},
		"two orders":                        {withOrder(issued("a", 1000), o1), withOrder(draft("b"), o2), ErrMergeTwoOrders},
		"payments in another currency":      {issued("a", 1000), usd(ext(issued("b", 1000, 1000))), ErrMergeCurrencies},
		"paid twice":                        {issued("a", 1000, 1000), ext(issued("b", 1000, 1000)), ErrMergeOverpaid},
		"one customer, one order, unpaid":   {withOrder(withCustomer(issued("a", 1000), c1), o1), withOrder(withCustomer(ext(issued("b", 1000)), c1), o1), nil},
		"another currency without payments": {issued("a", 1000), usd(ext(issued("b", 1000))), nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, CheckMerge(tc.keep, tc.drop, today), tc.want)
			if tc.want == nil {
				assert.NoError(t, CheckMerge(tc.keep, tc.drop, today))
			}
		})
	}
}

func TestCheckLocked(t *testing.T) {
	filedTo := dd.AddDate(0, 0, 20)
	lock := periods.Lock{VATTo: &filedTo}
	assert.ErrorIs(t, CheckLocked(draft("a"), []time.Time{dd}, lock), ErrMergeLocked, "a payment's entry is locked")
	assert.ErrorIs(t, CheckLocked(ext(issued("a", 1000)), nil, lock), ErrMergeLocked, "the filed return counted it")
	assert.NoError(t, CheckLocked(draft("a"), nil, lock))
	assert.NoError(t, CheckLocked(ext(issued("a", 1000)), []time.Time{dd.AddDate(0, 1, 0)}, periods.Lock{}))
}

func TestMergedWith(t *testing.T) {
	now := dd.AddDate(0, 0, 1)
	c := "c1"
	drop := draft("b")
	drop.CustomerID, drop.Reference, drop.Notes = &c, "PO-1", "thanks"

	keep := issued("a", 1000)
	got, changed := keep.MergedWith(drop, now)
	assert.False(t, changed, "an issued invoice stays as issued")
	assert.Equal(t, keep, got)

	d := draft("a")
	d.Notes = "mine"
	got, changed = d.MergedWith(drop, now)
	assert.True(t, changed)
	assert.Equal(t, &c, got.CustomerID)
	assert.Equal(t, "PO-1", got.Reference)
	assert.Equal(t, "mine", got.Notes, "its own fields win")
	assert.Equal(t, now, got.UpdatedAt)
}

// A super admin's merge runs past row-level security: invoices of two
// shops are refused as not found.
func TestCheckMerge_otherShop(t *testing.T) {
	keep, drop := draft("a"), draft("b")
	keep.TenantID, drop.TenantID = "shop-1", "shop-2"
	assert.ErrorIs(t, CheckMerge(keep, drop, dd), ErrNotFound)
}
