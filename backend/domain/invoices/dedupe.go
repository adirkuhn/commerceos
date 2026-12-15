package invoices

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/dedupe"
)

// RefEntity names sales invoices in dedupe.Ref.
const RefEntity = "invoice"

// Sources an invoice can come from.
const (
	// SourceManual: made here by hand (a draft, a quote or order turned
	// into one by hand counts too).
	SourceManual = "manual"
	// SourceOrder: made from a sales order (by hand or by an order rule).
	SourceOrder = "order"
	// SourceRecurring: made by a recurring invoice.
	SourceRecurring = "recurring"
	// SourceExternal: an invoice made elsewhere, typed in here.
	SourceExternal = "external"
	// SourceBookkeepingImport is the import of another bookkeeping app's
	// administration (its links are kept by the import itself; the
	// connection is the administration).
	SourceBookkeepingImport = "bookkeeping_import"
)

// Reason says why two invoices may be one.
type Reason string

const (
	// SameNumber: the same number, letters and digits aside from case.
	SameNumber Reason = "same_number"
	// SameOrder: one invoices an order the other's reference names.
	SameOrder Reason = "same_order"
	// SameAmount: the same customer, currency and total, dated within a
	// week.
	SameAmount Reason = "same_amount"
)

var reasonOrder = map[Reason]int{SameNumber: 0, SameOrder: 1, SameAmount: 2}

// amountWindow is how far apart two invoices of one customer and total
// may be dated and still look like one.
const amountWindow = 7 * 24 * time.Hour

// maxShared is how many invoices can share a customer, amount and week
// before it stops telling them apart (a weekly delivery of one price).
const maxShared = 3

// NumberKey is how invoice numbers compare: upper-cased, only letters and
// digits ("2026-0001" is "20260001"). The database's party_key() is the
// same, for the index numbers are looked up by.
func NumberKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SourceRef is a source that delivered a stored invoice, with the id it
// gave it ("" when it gives none).
type SourceRef struct {
	Source       string
	ConnectionID string
	ExternalID   string
}

// Stored is a stored invoice as dedupe compares and shows it: its fields
// and lines (for its total), and of its payments and sends only how many.
type Stored struct {
	Invoice
	Sources   []SourceRef
	Payments  int
	PaidMinor int64
	Sends     int
	// OrderKeys are the number and the id where it came from of the order
	// it invoices (none without one).
	OrderKeys []string
}

// Gross is the invoice's total, as printed.
func (s Stored) Gross() int64 { return s.Totals().Gross }

// HasTotal says the invoice's total is known: it has lines.
func (s Stored) HasTotal() bool { return len(s.Lines) > 0 }

// Own says the invoice is numbered in the shop's own series: issued here,
// not recorded from elsewhere. Such an invoice is never deleted.
func (s Stored) Own() bool { return s.Status == Issued && !s.External }

// day is the date it is dated: its issue date, else (a draft without one)
// the day it was made.
func (s Stored) day() time.Time {
	if s.IssueDate != nil {
		return dateOf(*s.IssueDate)
	}
	return dateOf(s.CreatedAt)
}

func (s Stored) deliveredAs(source, connectionID, externalID string) bool {
	for _, o := range s.Sources {
		if o.Source == source && o.ConnectionID == connectionID && o.ExternalID == externalID {
			return true
		}
	}
	return false
}

// otherFrom reports that the source (on the connection) delivered the
// invoice under another id than externalID: that source keeps the two
// apart, so they may be two.
func (s Stored) otherFrom(source, connectionID, externalID string) bool {
	for _, o := range s.Sources {
		if o.Source == source && o.ConnectionID == connectionID && o.ExternalID != externalID {
			return true
		}
	}
	return false
}

// Candidate is an invoice a source is about to store: its number, and
// its total incl. VAT when known. Source, ConnectionID and ExternalID name
// it at its source.
type Candidate struct {
	Number       string
	Currency     string
	Gross        int64
	HasTotal     bool
	Source       string
	ConnectionID string
	ExternalID   string
}

// NumberKeys are the candidates' numbers as they compare (NumberKey),
// each once: what to read the stored invoices that may be them by.
func NumberKeys(in []Candidate) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range in {
		if k := NumberKey(c.Number); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// MatchExisting finds which candidates are an invoice already stored,
// from any source, to link to instead of storing it again. In order:
//  1. the source delivered it before under the same id;
//  2. the one stored invoice with the same number (NumberKey) and of the
//     same sign, when both totals are known and agree in the same
//     currency.
//
// It links none when the candidate's source delivered the stored one
// under another id (that source keeps them apart: they may be two), nor
// to an invoice an earlier candidate of the batch claimed. The same
// customer, date and total alone never link (see Suspected).
func MatchExisting(in []Candidate, stored []Stored) []dedupe.Match {
	byNumber := map[string][]int{}
	for i, s := range stored {
		if k := NumberKey(s.Number); k != "" {
			byNumber[k] = append(byNumber[k], i)
		}
	}
	claimed := map[int]bool{}
	var out []dedupe.Match
	for ci, c := range in {
		found := -1
		if c.ExternalID != "" {
			for i, s := range stored {
				if s.deliveredAs(c.Source, c.ConnectionID, c.ExternalID) {
					found = i
					break
				}
			}
		}
		if found < 0 {
			found = byNumberOf(c, stored, byNumber[NumberKey(c.Number)])
		}
		if found < 0 || claimed[found] {
			continue
		}
		if c.ExternalID != "" && stored[found].otherFrom(c.Source, c.ConnectionID, c.ExternalID) {
			continue
		}
		claimed[found] = true
		out = append(out, dedupe.Match{Index: ci, ID: stored[found].ID})
	}
	return out
}

// byNumberOf is the one stored invoice among same (of c's number) of
// c's sign whose total agrees with c's; -1 otherwise.
func byNumberOf(c Candidate, stored []Stored, same []int) int {
	if NumberKey(c.Number) == "" || !c.HasTotal {
		return -1
	}
	var signed []int
	for _, i := range same {
		if (stored[i].Gross() < 0) == (c.Gross < 0) {
			signed = append(signed, i)
		}
	}
	if len(signed) != 1 {
		return -1
	}
	s := stored[signed[0]]
	if !s.HasTotal() || s.Currency != c.Currency || s.Gross() != c.Gross {
		return -1
	}
	return signed[0]
}

// Pair is two stored invoices that look like one: Keep is the one a merge
// keeps by default (see keepFirst), Drop the one it removes.
type Pair struct {
	Keep, Drop Stored
	Reasons    []Reason
	// Strong: the same number or order, with the same total in the same
	// currency. Any other pair is for the shop to judge.
	Strong bool
}

// keepFirst says a should be kept rather than b: the one issued in the
// shop's own series (it is never deleted), else an issued one, else the
// one with payments, then sends, else the one stored first.
func keepFirst(a, b Stored) bool {
	if a.Own() != b.Own() {
		return a.Own()
	}
	if (a.Status == Issued) != (b.Status == Issued) {
		return a.Status == Issued
	}
	if (a.Payments > 0) != (b.Payments > 0) {
		return a.Payments > 0
	}
	if (a.Sends > 0) != (b.Sends > 0) {
		return a.Sends > 0
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.ID < b.ID
}

// apart says two invoices are two whatever they share: an invoice and a
// credit note, two orders' invoices, or two of one recurring invoice.
func apart(a, b Stored) bool {
	if a.IsCreditNote() != b.IsCreditNote() {
		return true
	}
	if a.SalesOrderID != nil && b.SalesOrderID != nil && *a.SalesOrderID != *b.SalesOrderID {
		return true
	}
	return a.RecurringID != nil && b.RecurringID != nil && *a.RecurringID == *b.RecurringID
}

// Suspected lists the stored invoices that look stored twice, read-only:
// pairs with the same number; one invoicing an order the other's
// reference names; or of one customer, currency and total dated within a
// week. Never an invoice and a credit note, two orders' invoices or two
// of one recurring invoice; an amount many share pairs none of them. It
// never merges anything.
func Suspected(all []Stored) []Pair {
	type pairKey struct{ a, b string }
	pairs := map[pairKey]*Pair{}
	var order []pairKey
	add := func(x, y Stored, r Reason) {
		if x.ID == y.ID || apart(x, y) {
			return
		}
		keep, drop := x, y
		if keepFirst(y, x) {
			keep, drop = y, x
		}
		pk := pairKey{keep.ID, drop.ID}
		p, ok := pairs[pk]
		if !ok {
			p = &Pair{Keep: keep, Drop: drop}
			pairs[pk] = p
			order = append(order, pk)
		}
		for _, have := range p.Reasons {
			if have == r {
				return
			}
		}
		p.Reasons = append(p.Reasons, r)
	}

	byNumber := map[string][]int{}
	byOrderKey := map[string][]int{}
	byAmount := map[string][]int{}
	for i, s := range all {
		if k := NumberKey(s.Number); k != "" {
			byNumber[k] = append(byNumber[k], i)
		}
		for _, k := range s.OrderKeys {
			if k = strings.TrimSpace(k); k != "" {
				byOrderKey[k] = append(byOrderKey[k], i)
			}
		}
		if s.CustomerID != nil && s.HasTotal() {
			key := *s.CustomerID + "|" + s.Currency + "|" + strconv.FormatInt(s.Gross(), 10)
			byAmount[key] = append(byAmount[key], i)
		}
	}
	for _, g := range byNumber {
		for x := 0; x < len(g); x++ {
			for y := x + 1; y < len(g); y++ {
				add(all[g[x]], all[g[y]], SameNumber)
			}
		}
	}
	// An invoice without an order whose reference names an order that has
	// an invoice.
	for _, s := range all {
		if s.SalesOrderID != nil {
			continue
		}
		key, ok := OrderKeyOf(s.Reference)
		if !ok {
			continue
		}
		g := byOrderKey[key]
		if len(g) > maxShared {
			continue
		}
		for _, j := range g {
			add(all[j], s, SameOrder)
		}
	}
	for _, g := range byAmount {
		sort.Slice(g, func(x, y int) bool { return all[g[x]].day().Before(all[g[y]].day()) })
		// An invoice with more than maxShared of the group within a week
		// either side of it (itself included) is one of many: none pairs.
		crowded := make([]bool, len(g))
		for x := range g {
			d := all[g[x]].day()
			from := sort.Search(len(g), func(y int) bool { return !all[g[y]].day().Before(d.Add(-amountWindow)) })
			to := sort.Search(len(g), func(y int) bool { return all[g[y]].day().After(d.Add(amountWindow)) })
			crowded[x] = to-from > maxShared
		}
		for x := 0; x < len(g); x++ {
			for y := x + 1; y < len(g) && all[g[y]].day().Sub(all[g[x]].day()) <= amountWindow; y++ {
				if !crowded[x] && !crowded[y] {
					add(all[g[x]], all[g[y]], SameAmount)
				}
			}
		}
	}

	out := make([]Pair, 0, len(order))
	for _, pk := range order {
		p := pairs[pk]
		sort.Slice(p.Reasons, func(i, j int) bool { return reasonOrder[p.Reasons[i]] < reasonOrder[p.Reasons[j]] })
		p.Strong = strongPair(*p)
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Strong != b.Strong {
			return a.Strong
		}
		if !a.Drop.CreatedAt.Equal(b.Drop.CreatedAt) {
			return a.Drop.CreatedAt.After(b.Drop.CreatedAt)
		}
		return a.Drop.ID < b.Drop.ID
	})
	return out
}

func strongPair(p Pair) bool {
	same := p.Keep.HasTotal() && p.Drop.HasTotal() && p.Keep.Currency == p.Drop.Currency && p.Keep.Gross() == p.Drop.Gross()
	if !same {
		return false
	}
	for _, r := range p.Reasons {
		if r == SameNumber || r == SameOrder {
			return true
		}
	}
	return false
}

// DedupeStore reads stored invoices as dedupe compares them. Every call
// runs in the caller's tenant transaction.
type DedupeStore interface {
	// DedupeCandidates are the invoices whose number is one of
	// numberKeys (NumberKey); read by index.
	DedupeCandidates(ctx context.Context, numberKeys []string) ([]Stored, error)
	// AllStored are all the shop's invoices, for the duplicates list.
	AllStored(ctx context.Context) ([]Stored, error)
}
