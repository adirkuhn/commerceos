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
		// The same file, nothing read on it yet.
		other("file", func(o *incoming.Document) {
			o.SupplierID, o.Reference, o.Lines = nil, "", nil
			o.Attachments = []incoming.Attachment{{SHA256: "abc"}}
		}),
		other("ref", func(o *incoming.Document) { o.Reference = "inv 17" }),
		other("amount", func(o *incoming.Document) { o.Reference = ""; o.DocumentDate = &week; o.Lines[0].UnitPriceMinor = 1000 }),
		// Both numbered, the numbers differ: two documents of one total.
		other("numbered", func(o *incoming.Document) { o.Lines[0].UnitPriceMinor = 1000 }),
		other("late", func(o *incoming.Document) { o.DocumentDate = &eight; o.Lines[0].UnitPriceMinor = 1000 }),
		other("supplier", func(o *incoming.Document) { o.SupplierID = str("sup-2"); o.Reference = "INV-17" }),
		other("short", func(o *incoming.Document) { o.Reference = "INV-18" }),
	}, nil)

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
	got := incoming.Duplicates(*d, []incoming.Document{other("typo", func(o *incoming.Document) { o.Reference = "2026-004513" })}, nil)
	assert.Len(t, got, 1)
	d.Reference = "2026-004599"
	assert.Empty(t, incoming.Duplicates(*d, []incoming.Document{other("typo", func(o *incoming.Document) { o.Reference = "2026-004513" })}, nil))
}

// Files of a supplier's mail: its logo, its terms and the invoice itself.
var (
	logo  = incoming.Attachment{FileName: "image001.png", ContentType: "image/png", SHA256: "logo"}
	terms = incoming.Attachment{FileName: "terms.pdf", ContentType: "application/pdf", SHA256: "terms"}
)

func invoicePDF(sha string) incoming.Attachment {
	return incoming.Attachment{FileName: "invoice.pdf", ContentType: "application/pdf", SHA256: sha}
}

func dupIDs(got []incoming.Duplicate) map[string][]incoming.Reason {
	out := map[string][]incoming.Reason{}
	for _, g := range got {
		out[g.Document.ID] = g.Reasons
	}
	return out
}

func TestDuplicates_SharedLogoAndTermsAreNotTheInvoice(t *testing.T) {
	later := day.AddDate(0, 1, 0)
	a := other("a", func(o *incoming.Document) { o.Attachments = []incoming.Attachment{invoicePDF("inv-a"), logo, terms} })
	b := other("b", func(o *incoming.Document) {
		o.Reference, o.DocumentDate, o.Lines[0].UnitPriceMinor = "X-2", &later, 4500
		o.Attachments = []incoming.Attachment{invoicePDF("inv-b"), logo, terms}
	})
	assert.Empty(t, incoming.Duplicates(a, []incoming.Document{b}, nil))
}

func TestDuplicates_SharedLogoButSameReferenceAndTotal(t *testing.T) {
	a := other("a", func(o *incoming.Document) { o.Attachments = []incoming.Attachment{logo} })
	b := other("b", func(o *incoming.Document) { o.Attachments = []incoming.Attachment{logo} })
	got := incoming.Duplicates(a, []incoming.Document{b}, nil)
	assert.Equal(t, []incoming.Reason{incoming.SameFile, incoming.SameReference, incoming.SameAmount}, dupIDs(got)["b"])
}

func TestDuplicates_TheSameInvoiceTwice(t *testing.T) {
	a := other("a", func(o *incoming.Document) { o.Attachments = []incoming.Attachment{invoicePDF("inv"), logo} })
	b := other("b", func(o *incoming.Document) {
		o.SupplierID, o.Reference = nil, ""
		o.Attachments = []incoming.Attachment{invoicePDF("inv")}
	})
	got := incoming.Duplicates(a, []incoming.Document{b}, nil)
	assert.Equal(t, map[string][]incoming.Reason{"b": {incoming.SameFile}}, dupIDs(got))

	pairs := incoming.Suspected([]incoming.Stored{{Document: a}, {Document: b}})
	if assert.Len(t, pairs, 1) {
		assert.Equal(t, []incoming.Reason{incoming.SameFile}, pairs[0].Reasons)
		assert.True(t, pairs[0].Strong)
	}
}

func TestDuplicates_TheSameInvoiceNotReadYet(t *testing.T) {
	a := other("a", func(o *incoming.Document) { o.Attachments = []incoming.Attachment{invoicePDF("inv")} })
	empty := incoming.Document{ID: "b", Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR",
		Attachments: []incoming.Attachment{invoicePDF("inv")}}
	assert.Equal(t, map[string][]incoming.Reason{"b": {incoming.SameFile}}, dupIDs(incoming.Duplicates(a, []incoming.Document{empty}, nil)))

	pairs := incoming.Suspected([]incoming.Stored{{Document: a}, {Document: empty}})
	if assert.Len(t, pairs, 1) {
		assert.True(t, pairs[0].Strong, "nothing to disagree with")
	}

	empty.Lines = []incoming.Line{{QuantityMilli: 1000}}
	assert.Equal(t, map[string][]incoming.Reason{"b": {incoming.SameFile}}, dupIDs(incoming.Duplicates(a, []incoming.Document{empty}, nil)),
		"an empty line is no total yet")
}

func TestDuplicates_TheSameFileWithOtherValues(t *testing.T) {
	a := other("a", func(o *incoming.Document) { o.Attachments = []incoming.Attachment{invoicePDF("inv")} })
	for name, mod := range map[string]func(*incoming.Document){
		"reference": func(o *incoming.Document) { o.Reference = "X-9" },
		"total":     func(o *incoming.Document) { o.Lines[0].UnitPriceMinor = 1999 },
		"date": func(o *incoming.Document) {
			far := day.AddDate(0, 2, 0)
			o.Reference, o.DocumentDate = "", &far
		},
	} {
		b := other("b", func(o *incoming.Document) { mod(o); o.Attachments = []incoming.Attachment{invoicePDF("inv")} })
		assert.NotContains(t, dupIDs(incoming.Duplicates(a, []incoming.Document{b}, nil))["b"], incoming.SameFile, name)
		for _, p := range incoming.Suspected([]incoming.Stored{{Document: a}, {Document: b}}) {
			assert.NotContains(t, p.Reasons, incoming.SameFile, name)
		}
	}
}

func TestDuplicates_DifferentSuppliersSharingAnImage(t *testing.T) {
	sig := incoming.Attachment{FileName: "image003.jpg", ContentType: "image/jpeg", SHA256: "sig"}
	a := other("a", func(o *incoming.Document) { o.Attachments = []incoming.Attachment{sig} })
	b := other("b", func(o *incoming.Document) {
		o.SupplierID, o.Reference, o.Lines[0].UnitPriceMinor = str("sup-2"), "Y-7", 3000
		o.Attachments = []incoming.Attachment{sig}
	})
	assert.Empty(t, incoming.Duplicates(a, []incoming.Document{b}, nil))
	assert.Empty(t, incoming.Suspected([]incoming.Stored{{Document: a}, {Document: b}}))
}

func TestDuplicates_ImagesBesideAPDFAndBoilerplateDoNotCount(t *testing.T) {
	// Same values but no reference on one: only a shared main file says
	// they are one; a logo beside the PDF, or a file on two other
	// documents too, says nothing.
	a := other("a", func(o *incoming.Document) {
		o.Reference = ""
		o.Attachments = []incoming.Attachment{invoicePDF("inv-a"), logo}
	})
	b := other("b", func(o *incoming.Document) {
		o.Reference = ""
		o.Attachments = []incoming.Attachment{invoicePDF("inv-b"), logo}
	})
	got := incoming.Duplicates(a, []incoming.Document{b}, nil)
	assert.NotContains(t, dupIDs(got)["b"], incoming.SameFile, "a logo beside the invoice PDF")

	a.Attachments, b.Attachments = []incoming.Attachment{invoicePDF("inv-a"), terms}, []incoming.Attachment{invoicePDF("inv-b"), terms}
	assert.NotContains(t, dupIDs(incoming.Duplicates(a, []incoming.Document{b}, incoming.Shared{"terms": 3}))["b"], incoming.SameFile,
		"on two other documents too: boilerplate")
	assert.Contains(t, dupIDs(incoming.Duplicates(a, []incoming.Document{b}, incoming.Shared{"terms": 2}))["b"], incoming.SameFile)

	c := other("c", func(o *incoming.Document) {
		o.Reference = ""
		o.Attachments = []incoming.Attachment{invoicePDF("inv-c"), terms}
	})
	for _, p := range incoming.Suspected([]incoming.Stored{{Document: a}, {Document: b}, {Document: c}}) {
		assert.NotContains(t, p.Reasons, incoming.SameFile, "Suspected counts the shared files itself")
	}
}

func TestDuplicates_TheSameInvoiceThreeTimes(t *testing.T) {
	copyOf := func(id string) incoming.Document {
		return other(id, func(o *incoming.Document) { o.Attachments = []incoming.Attachment{invoicePDF("inv")} })
	}
	a, b, c := copyOf("a"), copyOf("b"), copyOf("c")
	got := incoming.Duplicates(a, []incoming.Document{b, c}, incoming.Shared{"inv": 3})
	assert.Contains(t, dupIDs(got)["b"], incoming.SameFile, "its only file is the document itself")
	pairs := incoming.Suspected([]incoming.Stored{{Document: a}, {Document: b}, {Document: c}})
	assert.Len(t, pairs, 3)
}
