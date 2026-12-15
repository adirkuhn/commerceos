package incoming_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/incoming"
)

// stored is a booked purchase invoice of sup-1, "F-100", 10.00, with one
// file "aaa", stored at minute n.
func stored(id string, n int, mod func(*incoming.Stored)) incoming.Stored {
	s := incoming.Stored{Document: incoming.Document{ID: id, Kind: incoming.PurchaseInvoice, Status: incoming.Booked,
		SupplierID: str("sup-1"), Reference: "F-100", DocumentDate: &day, Currency: "EUR",
		Lines:       []incoming.Line{{QuantityMilli: 1000, UnitPriceMinor: 1000}},
		Attachments: []incoming.Attachment{{SHA256: "aaa"}},
		CreatedAt:   day.Add(time.Duration(n) * time.Minute)}}
	if mod != nil {
		mod(&s)
	}
	return s
}

func cand(mod func(*incoming.Candidate)) incoming.Candidate {
	c := incoming.Candidate{Kind: incoming.PurchaseInvoice, SupplierID: str("sup-1"), Reference: "F-100", DocumentDate: &day,
		Currency: "EUR", Owed: 1000, HasTotal: true, Source: incoming.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "77"}
	if mod != nil {
		mod(&c)
	}
	return c
}

func TestMatchExisting_SameFileLinks(t *testing.T) {
	up := incoming.Candidate{Kind: incoming.PurchaseInvoice, Files: []string{"aaa"}, Source: incoming.SourceUpload}
	got := incoming.MatchExisting([]incoming.Candidate{up}, []incoming.Stored{stored("d1", 0, nil)})
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "d1"}}, got)
}

func TestMatchExisting_SameFileMailedTwiceLinks(t *testing.T) {
	mail := incoming.Candidate{Kind: incoming.PurchaseInvoice, Files: []string{"aaa"}, Source: incoming.SourceEmail}
	s := stored("d1", 0, func(s *incoming.Stored) { s.Sources = []incoming.SourceRef{{Source: incoming.SourceEmail}} })
	assert.Len(t, incoming.MatchExisting([]incoming.Candidate{mail}, []incoming.Stored{s}), 1)
}

func TestMatchExisting_FileSharedByTwoOrConflictingLinksNone(t *testing.T) {
	up := incoming.Candidate{Kind: incoming.PurchaseInvoice, Files: []string{"aaa"}, Source: incoming.SourceUpload}
	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{up}, []incoming.Stored{stored("d1", 0, nil), stored("d2", 1, nil)}),
		"two documents hold the file")

	other := cand(func(c *incoming.Candidate) { c.Files = []string{"aaa"}; c.Reference = "F-999"; c.Owed = 5 })
	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{other}, []incoming.Stored{stored("d1", 0, nil)}),
		"same file, another reference")

	two := incoming.Candidate{Kind: incoming.PurchaseInvoice, Files: []string{"aaa", "bbb"}, Source: incoming.SourceUpload}
	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{two}, []incoming.Stored{stored("d1", 0, nil)}),
		"the stored one lacks a file of the candidate")
}

func TestMatchExisting_SupplierAndReference(t *testing.T) {
	plain := func(s *incoming.Stored) { s.Attachments = nil }
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "d1"}},
		incoming.MatchExisting([]incoming.Candidate{cand(func(c *incoming.Candidate) { c.Reference = "f 100" })}, []incoming.Stored{stored("d1", 0, plain)}),
		"same supplier, same reference written otherwise, same total")

	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{cand(func(c *incoming.Candidate) { c.Owed = 1001 })}, []incoming.Stored{stored("d1", 0, plain)}),
		"totals differ: proposed only")
	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{cand(nil)}, []incoming.Stored{stored("d1", 0, func(s *incoming.Stored) {
		s.Attachments, s.Status, s.Lines = nil, incoming.Draft, nil
	})}), "the stored total is unknown")
	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{cand(nil)}, []incoming.Stored{stored("d1", 0, plain), stored("d2", 1, plain)}),
		"two stored with that reference")
	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{cand(func(c *incoming.Candidate) { c.Kind = incoming.CreditNote; c.Owed = -1000 })},
		[]incoming.Stored{stored("d1", 0, plain)}), "a credit note is not the invoice")
}

func TestMatchExisting_SameSourceUnderAnotherIDIsNeverFolded(t *testing.T) {
	s := stored("d1", 0, func(s *incoming.Stored) {
		s.Sources = []incoming.SourceRef{{Source: incoming.SourceBookkeepingImport, ConnectionID: "adm", ExternalID: "76"}}
	})
	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{cand(func(c *incoming.Candidate) { c.Files = []string{"aaa"} })}, []incoming.Stored{s}))
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "d1"}},
		incoming.MatchExisting([]incoming.Candidate{cand(func(c *incoming.Candidate) { c.ExternalID = "76"; c.Reference = "other" })}, []incoming.Stored{s}),
		"the same id of the same source is the same document")
	other := cand(func(c *incoming.Candidate) { c.ConnectionID = "adm-2" })
	assert.Len(t, incoming.MatchExisting([]incoming.Candidate{other}, []incoming.Stored{s}), 1, "another administration")
}

func TestMatchExisting_OneToOnePerBatch(t *testing.T) {
	up := incoming.Candidate{Kind: incoming.PurchaseInvoice, Files: []string{"aaa"}, Source: incoming.SourceEmail}
	got := incoming.MatchExisting([]incoming.Candidate{up, up}, []incoming.Stored{stored("d1", 0, nil)})
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "d1"}}, got)
}

func TestMatchExisting_SameSupplierDateAndTotalNeverLinks(t *testing.T) {
	receipt := func(s *incoming.Stored) { s.Kind, s.Reference, s.Attachments = incoming.Receipt, "", nil }
	c := cand(func(c *incoming.Candidate) { c.Kind, c.Reference = incoming.Receipt, "" })
	assert.Empty(t, incoming.MatchExisting([]incoming.Candidate{c}, []incoming.Stored{stored("d1", 0, receipt)}))
}

func TestLookupKeys(t *testing.T) {
	files, sups := incoming.LookupKeys([]incoming.Candidate{
		cand(func(c *incoming.Candidate) { c.Files = []string{"aaa", "bbb"} }),
		cand(func(c *incoming.Candidate) { c.Files = []string{"aaa"} }),
		cand(func(c *incoming.Candidate) { c.SupplierID = str("sup-2"); c.Reference = "" }),
	})
	assert.Equal(t, []string{"aaa", "bbb"}, files)
	assert.Equal(t, []string{"sup-1"}, sups, "a supplier is looked up with a reference only")
}

func TestSuspected(t *testing.T) {
	week := day.AddDate(0, 0, 6)
	all := []incoming.Stored{
		stored("orig", 0, nil),
		stored("upload", 1, func(s *incoming.Stored) { s.Status, s.SupplierID, s.Reference, s.Lines = incoming.Draft, nil, "", nil }),
		stored("ref", 2, func(s *incoming.Stored) { s.Attachments = []incoming.Attachment{{SHA256: "ccc"}}; s.Reference = "f100" }),
		stored("week", 3, func(s *incoming.Stored) {
			s.Kind, s.Reference, s.DocumentDate, s.Attachments = incoming.Receipt, "", &week, []incoming.Attachment{{SHA256: "ddd"}}
		}),
		stored("numbered", 4, func(s *incoming.Stored) { s.Reference = "F-101"; s.Attachments = nil }),
		stored("elsewhere", 5, func(s *incoming.Stored) { s.SupplierID = str("sup-9"); s.Attachments = nil }),
	}
	got := incoming.Suspected(all)
	type pk struct{ keep, drop string }
	reasons := map[pk][]incoming.Reason{}
	strong := map[pk]bool{}
	for _, p := range got {
		reasons[pk{p.Keep.ID, p.Drop.ID}] = p.Reasons
		strong[pk{p.Keep.ID, p.Drop.ID}] = p.Strong
	}
	assert.Equal(t, map[pk][]incoming.Reason{
		{"orig", "upload"}: {incoming.SameFile},
		{"orig", "ref"}:    {incoming.SameReference, incoming.SameAmount},
		{"orig", "week"}:   {incoming.SameAmount},
		{"ref", "week"}:    {incoming.SameAmount},
		// a receipt without a number may be invoice F-101
		{"week", "numbered"}: {incoming.SameAmount},
	}, reasons, "F-101 is not F-100, though of the same amount; another supplier's is not compared")
	assert.True(t, strong[pk{"orig", "upload"}])
	assert.True(t, strong[pk{"orig", "ref"}])
	assert.False(t, strong[pk{"orig", "week"}])
	assert.True(t, got[0].Strong && got[1].Strong && !got[2].Strong, "strong pairs first")
}

func TestSuspected_KeepsTheBookedOneOrTheOneWithPayments(t *testing.T) {
	draftOne := stored("a", 0, func(s *incoming.Stored) { s.Status = incoming.Draft })
	booked := stored("b", 1, nil)
	got := incoming.Suspected([]incoming.Stored{draftOne, booked})
	assert.Equal(t, "b", got[0].Keep.ID)

	paid := stored("c", 2, func(s *incoming.Stored) { s.Payments = 1 })
	got = incoming.Suspected([]incoming.Stored{booked, paid})
	assert.Equal(t, "c", got[0].Keep.ID)
}

func TestSuspected_AFileManyShareTellsNothing(t *testing.T) {
	terms := func(s *incoming.Stored) { s.Attachments = []incoming.Attachment{{SHA256: "terms"}}; s.SupplierID = nil }
	assert.Empty(t, incoming.Suspected([]incoming.Stored{stored("a", 0, terms), stored("b", 1, terms), stored("c", 2, terms), stored("d", 3, terms)}))
}
