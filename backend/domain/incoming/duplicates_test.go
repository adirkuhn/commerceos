package incoming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

func other(id string, mod func(*incoming.Document)) incoming.Document {
	d := incoming.Document{ID: id, Kind: incoming.PurchaseInvoice, SupplierID: str("sup-1"), Reference: "X-1", DocumentDate: &day, Currency: "EUR",
		Lines: []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 999}}}
	mod(&d)
	return d
}

func TestDuplicates(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice, line("a", 1000, 1000, 0))
	d.Attachments = []incoming.Attachment{{SHA256: "abc"}}
	week := day.AddDate(0, 0, 7)
	eight := day.AddDate(0, 0, 8)

	got := incoming.Duplicates(*d, []incoming.Document{
		*d, // itself
		other("file", func(o *incoming.Document) { o.SupplierID = nil; o.Attachments = []incoming.Attachment{{SHA256: "abc"}} }),
		other("ref", func(o *incoming.Document) { o.Reference = "inv 17" }),
		other("amount", func(o *incoming.Document) { o.Reference = ""; o.DocumentDate = &week; o.Lines[0].UnitPriceMinor = 1000 }),
		// Both numbered, the numbers differ: two documents of one total.
		other("numbered", func(o *incoming.Document) { o.Lines[0].UnitPriceMinor = 1000 }),
		other("late", func(o *incoming.Document) { o.DocumentDate = &eight; o.Lines[0].UnitPriceMinor = 1000 }),
		other("supplier", func(o *incoming.Document) { o.SupplierID = str("sup-2"); o.Reference = "INV-17" }),
		other("short", func(o *incoming.Document) { o.Reference = "INV-18" }),
	})

	byID := map[string][]incoming.Reason{}
	for _, g := range got {
		byID[g.Document.ID] = g.Reasons
	}
	assert.Equal(t, map[string][]incoming.Reason{
		"file":   {incoming.SameFile},
		"ref":    {incoming.SameReference},
		"amount": {incoming.SameAmount},
	}, byID)
}

func TestDuplicates_OneTypoOnALongReference(t *testing.T) {
	d := draft(t, incoming.PurchaseInvoice)
	d.Reference = "2026-004512"
	got := incoming.Duplicates(*d, []incoming.Document{other("typo", func(o *incoming.Document) { o.Reference = "2026-004513" })})
	assert.Len(t, got, 1)
	d.Reference = "2026-004599"
	assert.Empty(t, incoming.Duplicates(*d, []incoming.Document{other("typo", func(o *incoming.Document) { o.Reference = "2026-004513" })}))
}
