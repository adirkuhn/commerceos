package invoices

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/dedupe"
)

var dd = time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

// stored is an invoice of one line of price (incl. no VAT, so its total is
// price), issued with number when number is not "".
func stored(id, number string, price int64, mods ...func(*Stored)) Stored {
	s := Stored{Invoice: Invoice{ID: id, Number: number, Status: Draft, Currency: "EUR", CreatedAt: dd,
		Lines: []Line{{QuantityMilli: 1000, UnitPriceMinor: price}}}}
	if number != "" {
		s.Status, s.IssueDate = Issued, ptr(dd)
	}
	for _, m := range mods {
		m(&s)
	}
	return s
}

func external(s *Stored)                { s.External = true }
func customer(id string) func(*Stored)  { return func(s *Stored) { s.CustomerID = &id } }
func dated(d time.Time) func(*Stored)   { return func(s *Stored) { s.IssueDate = &d } }
func created(d time.Time) func(*Stored) { return func(s *Stored) { s.CreatedAt = d } }
func from(source, conn, ext string) func(*Stored) {
	return func(s *Stored) {
		s.Sources = append(s.Sources, SourceRef{Source: source, ConnectionID: conn, ExternalID: ext})
	}
}

func TestNumberKey(t *testing.T) {
	assert.Equal(t, "20260001", NumberKey(" 2026-0001 "))
	assert.Equal(t, "INV12", NumberKey("inv/12"))
	assert.Equal(t, "", NumberKey("--"))
}

func imported(number string, gross int64, ext string) Candidate {
	return Candidate{Number: number, Currency: "EUR", Gross: gross, HasTotal: true, Source: SourceBookkeepingImport, ConnectionID: "adm", ExternalID: ext}
}

func TestMatchExisting_SameNumberAndTotal(t *testing.T) {
	own := stored("a", "2026-0001", 1000)
	got := MatchExisting([]Candidate{imported("20260001", 1000, "1")}, []Stored{own})
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "a"}}, got)
}

func TestMatchExisting_ProposesOnly(t *testing.T) {
	tests := map[string]struct {
		c      Candidate
		stored []Stored
	}{
		"another total":    {imported("2026-0001", 999, "1"), []Stored{stored("a", "2026-0001", 1000)}},
		"another currency": {Candidate{Number: "2026-0001", Currency: "USD", Gross: 1000, HasTotal: true}, []Stored{stored("a", "2026-0001", 1000)}},
		"total unknown":    {Candidate{Number: "2026-0001", Currency: "EUR"}, []Stored{stored("a", "2026-0001", 1000)}},
		"two with it":      {imported("1", 1000, "1"), []Stored{stored("a", "1", 1000), stored("b", "1", 1000, external)}},
		"the other sign":   {imported("1", -1000, "1"), []Stored{stored("a", "1", 1000)}},
		"no number":        {imported("", 1000, "1"), []Stored{stored("a", "", 1000)}},
		// The import keeps the stored one apart from this record: two.
		"same source": {imported("1", 1000, "2"), []Stored{stored("a", "1", 1000, external, from(SourceBookkeepingImport, "adm", "1"))}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Empty(t, MatchExisting([]Candidate{tc.c}, tc.stored))
		})
	}
}

func TestMatchExisting_SameSourceIDAndOneToOne(t *testing.T) {
	s := []Stored{stored("a", "1", 1000, external, from(SourceBookkeepingImport, "adm", "9")), stored("b", "2", 500)}
	got := MatchExisting([]Candidate{imported("x", 1, "9"), imported("2", 500, "3"), imported("2", 500, "4")}, s)
	assert.Equal(t, []dedupe.Match{{Index: 0, ID: "a"}, {Index: 1, ID: "b"}}, got, "a stored invoice is claimed once per batch")
	assert.Equal(t, []string{"X", "2"}, NumberKeys([]Candidate{imported("x", 1, "9"), imported("2", 1, "3"), imported("2", 1, "4")}))
}

func TestSuspected_Reasons(t *testing.T) {
	order := "o1"
	all := []Stored{
		stored("own", "2026-0001", 1000, customer("c"), func(s *Stored) { s.SalesOrderID = &order; s.OrderKeys = []string{"1001", "woo-77"} }),
		stored("ext", "20260001", 1000, external, customer("c"), dated(dd.AddDate(0, 0, 2)), func(s *Stored) { s.Reference = "Order #1001" }),
		stored("draft", "", 1000, customer("c"), created(dd.AddDate(0, 0, 3))),
	}
	pairs := Suspected(all)
	require.Len(t, pairs, 1, "the draft shares only a customer, a total and a week")
	assert.Equal(t, "own", pairs[0].Keep.ID)
	assert.Equal(t, "ext", pairs[0].Drop.ID)
	assert.Equal(t, []Reason{SameNumber, SameOrder}, pairs[0].Reasons)
	assert.True(t, pairs[0].Strong)
}

func TestSuspected_SameNumberOtherTotalIsWeak(t *testing.T) {
	pairs := Suspected([]Stored{stored("a", "7", 1000), stored("b", "7", 900, external)})
	require.Len(t, pairs, 1)
	assert.False(t, pairs[0].Strong, "the shop judges a pair whose totals differ")
}

func TestSuspected_Apart(t *testing.T) {
	o1, o2, rec := "o1", "o2", "r"
	tests := map[string][]Stored{
		"two orders": {stored("a", "", 1000, customer("c"), func(s *Stored) { s.SalesOrderID = &o1 }),
			stored("b", "", 1000, customer("c"), func(s *Stored) { s.SalesOrderID = &o2 })},
		"one recurring invoice": {stored("a", "1", 1000, customer("c"), func(s *Stored) { s.RecurringID = &rec }),
			stored("b", "2", 1000, customer("c"), dated(dd.AddDate(0, 0, 7)), func(s *Stored) { s.RecurringID = &rec })},
		"invoice and credit note": {stored("a", "1", 1000), stored("b", "1", 1000, func(s *Stored) { s.CreditsInvoiceID = ptr("x") })},
		// Till sales all go to one walk-in customer: a total and a week
		// never make two invoices one.
		"two numbers, one total": {stored("a", "POS-1001", 1000, external, customer("guest")),
			stored("b", "POS-1002", 1000, external, customer("guest"), dated(dd.AddDate(0, 0, 3)))},
		"two numbers, one day": {stored("a", "2026-0001", 1000, customer("c")),
			stored("b", "2026-0002", 1000, customer("c"))},
		"a draft of one total": {stored("a", "2026-0001", 1000, customer("c")),
			stored("b", "", 1000, customer("c"), created(dd.AddDate(0, 0, 1)))},
	}
	for name, all := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Empty(t, Suspected(all))
		})
	}
}

func TestSuspected_KeepsOwnIssuedFirst(t *testing.T) {
	ext := stored("ext", "7", 1000, external, created(dd.AddDate(0, 0, -5)), func(s *Stored) { s.Payments = 1 })
	own := stored("own", "7", 1000)
	pairs := Suspected([]Stored{ext, own})
	require.Len(t, pairs, 1)
	assert.Equal(t, "own", pairs[0].Keep.ID, "one issued in the shop's series is never removed")
}
