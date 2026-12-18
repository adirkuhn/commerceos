package incoming

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/adirkuhn/commerceos/domain/dedupe"
)

// RefEntity names incoming documents in dedupe.Ref.
const RefEntity = "incoming_document"

// Sources a document can come from.
const (
	SourceUpload = "upload"
	SourceEmail  = "email"
	// SourcePurchaseOrder is a purchase order's receiving: the invoice
	// uploaded on the order.
	SourcePurchaseOrder = "purchase_order"
	// SourceBookkeepingImport is the import of another bookkeeping app's
	// administration (its links are kept by the import itself; the
	// connection is the administration).
	SourceBookkeepingImport = "bookkeeping_import"
)

// SourceRef is a source that delivered a stored document, with the id it
// gave it ("" when it gives none).
type SourceRef struct {
	Source       string
	ConnectionID string
	ExternalID   string
}

// Stored is a stored document as dedupe compares and shows it: its
// fields, its lines (for its total) and its files (for their hashes), but
// of its payments only how many and how much.
type Stored struct {
	Document
	Sources   []SourceRef
	Payments  int
	PaidMinor int64
}

// HasTotal says the document's total is known: a payable one with lines.
func (s Stored) HasTotal() bool { return hasTotal(s.Document) }

// files are the hashes of the document's files, each once.
func (s Stored) files() map[string]bool {
	out := map[string]bool{}
	for _, a := range s.Attachments {
		if a.SHA256 != "" {
			out[a.SHA256] = true
		}
	}
	return out
}

// otherFrom reports that the source (on the connection) delivered the
// document under another id than externalID: that source keeps the two
// apart, so they may be two.
func (s Stored) otherFrom(source, connectionID, externalID string) bool {
	for _, o := range s.Sources {
		if o.Source == source && o.ConnectionID == connectionID && o.ExternalID != externalID {
			return true
		}
	}
	return false
}

func (s Stored) deliveredAs(source, connectionID, externalID string) bool {
	for _, o := range s.Sources {
		if o.Source == source && o.ConnectionID == connectionID && o.ExternalID == externalID {
			return true
		}
	}
	return false
}

// Candidate is a document a source is about to store. Owed is its total
// as the books count it (see Document.Owed), known when HasTotal. Files
// are its files' sha256. Source, ConnectionID and ExternalID name it at
// its source; ExternalID is set only by a source that tells its own
// records apart by id (the bookkeeping import), not by an upload or a
// mail.
type Candidate struct {
	Kind         Kind
	SupplierID   *string
	Reference    string
	DocumentDate *time.Time
	Currency     string
	Owed         int64
	HasTotal     bool
	Files        []string
	Source       string
	ConnectionID string
	ExternalID   string
}

func (c Candidate) refKey() string { return refKey(c.Reference) }

// LookupKeys are what to read the stored documents that may be the
// candidates by (DedupeStore.DedupeCandidates): their files' hashes and
// their suppliers.
func LookupKeys(in []Candidate) (files, suppliers []string) {
	seenFile, seenSupplier := map[string]bool{}, map[string]bool{}
	for _, c := range in {
		for _, f := range c.Files {
			if f != "" && !seenFile[f] {
				seenFile[f] = true
				files = append(files, f)
			}
		}
		if c.SupplierID != nil && c.refKey() != "" && !seenSupplier[*c.SupplierID] {
			seenSupplier[*c.SupplierID] = true
			suppliers = append(suppliers, *c.SupplierID)
		}
	}
	return files, suppliers
}

// MatchExisting finds which candidates are a document already stored,
// from any source, to link to instead of storing it again. In order:
//  1. the source delivered it before under the same id;
//  2. the one stored document holding every file of the candidate (the
//     same file uploaded or mailed twice, or imported after an upload),
//     unless the two name different suppliers or different references;
//  3. the one stored document of the same supplier with the same
//     reference (letters and digits, case aside), when both totals are
//     known and agree.
//
// It links none when the candidate's source delivered the stored one
// under another id (that source keeps them apart: they may be two), nor
// to a stored document an earlier candidate of the batch claimed. The same
// supplier, date and total alone never link: two receipts of one shop on
// one day for one amount may well be two (see Suspected).
func MatchExisting(in []Candidate, stored []Stored) []dedupe.Match {
	files := make([]map[string]bool, len(stored))
	byRef := map[string][]int{}
	for i, s := range stored {
		files[i] = s.files()
		if s.SupplierID != nil {
			if k := refKey(s.Reference); k != "" {
				key := *s.SupplierID + "|" + k
				byRef[key] = append(byRef[key], i)
			}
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
			found = byFiles(c, stored, files)
		}
		if found < 0 {
			found = byReference(c, stored, byRef)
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

// byFiles is the one stored document holding all of c's files; -1 for
// none, several, or one that names another supplier or reference.
func byFiles(c Candidate, stored []Stored, files []map[string]bool) int {
	if len(c.Files) == 0 {
		return -1
	}
	found := -1
	for i := range stored {
		all := true
		for _, f := range c.Files {
			if !files[i][f] {
				all = false
				break
			}
		}
		if !all {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	if found < 0 {
		return -1
	}
	s := stored[found]
	if c.SupplierID != nil && s.SupplierID != nil && *c.SupplierID != *s.SupplierID {
		return -1
	}
	if a, b := c.refKey(), refKey(s.Reference); a != "" && b != "" && a != b {
		return -1
	}
	return found
}

// byReference is the one stored document of c's supplier and reference,
// of the same sign, whose total agrees with c's; -1 otherwise.
func byReference(c Candidate, stored []Stored, byRef map[string][]int) int {
	if c.SupplierID == nil || c.refKey() == "" {
		return -1
	}
	var same []int
	for _, i := range byRef[*c.SupplierID+"|"+c.refKey()] {
		if stored[i].Kind.Sign() == c.Kind.Sign() {
			same = append(same, i)
		}
	}
	if len(same) != 1 {
		return -1
	}
	s := stored[same[0]]
	if !c.HasTotal || !s.HasTotal() || s.Currency != c.Currency || s.Owed() != c.Owed {
		return -1
	}
	return same[0]
}

// maxShared is how many documents can share a main file, or a supplier,
// amount and week, before it stops telling them apart: a daily coffee.
const maxShared = 3

// Pair is two stored documents that look like one: Keep is the one a
// merge keeps by default (the booked one, else the one with payments,
// else the one stored first), Drop the one it removes.
type Pair struct {
	Keep, Drop Stored
	Reasons    []Reason
	// Strong: the same file, or the same supplier and reference with the
	// same total. Any other pair is for the shop to judge.
	Strong bool
}

// keepFirst says a should be kept rather than b.
func keepFirst(a, b Stored) bool {
	if (a.Status == Booked) != (b.Status == Booked) {
		return a.Status == Booked
	}
	if (a.Payments > 0) != (b.Payments > 0) {
		return a.Payments > 0
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.ID < b.ID
}

// Suspected lists the stored documents that look stored twice, read-only:
// pairs sharing their main file (see mainFiles; boilerplate counted over
// all) whose values agree (valuesAgree); of one supplier with the same
// reference; or of
// one supplier, currency and total dated within a week of each other,
// unless both have references and they differ. A file or an amount many
// documents share pairs none of them. It never merges anything.
func Suspected(all []Stored) []Pair {
	type pairKey struct{ a, b string }
	pairs := map[pairKey]*Pair{}
	var order []pairKey
	add := func(x, y Stored, r Reason) {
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

	shared := Shared{}
	for _, s := range all {
		for f := range s.files() {
			shared[f]++
		}
	}
	byFile := map[string][]int{}
	byRef := map[string][]int{}
	byAmount := map[string][]int{}
	for i, s := range all {
		for f := range mainFiles(s.Attachments, shared) {
			byFile[f] = append(byFile[f], i)
		}
		if s.SupplierID == nil {
			continue
		}
		if k := refKey(s.Reference); k != "" {
			key := *s.SupplierID + "|" + k
			byRef[key] = append(byRef[key], i)
		}
		if s.HasTotal() && s.DocumentDate != nil {
			key := *s.SupplierID + "|" + s.Currency + "|" + strconv.FormatInt(s.Owed(), 10)
			byAmount[key] = append(byAmount[key], i)
		}
	}
	for _, g := range byFile {
		if len(g) < 2 || len(g) > maxShared {
			continue
		}
		for x := 0; x < len(g); x++ {
			for y := x + 1; y < len(g); y++ {
				if valuesAgree(all[g[x]].Document, all[g[y]].Document) {
					add(all[g[x]], all[g[y]], SameFile)
				}
			}
		}
	}
	for _, g := range byRef {
		for x := 0; x < len(g); x++ {
			for y := x + 1; y < len(g); y++ {
				if all[g[x]].Kind.Sign() == all[g[y]].Kind.Sign() {
					add(all[g[x]], all[g[y]], SameReference)
				}
			}
		}
	}
	for _, g := range byAmount {
		sort.Slice(g, func(x, y int) bool { return all[g[x]].DocumentDate.Before(*all[g[y]].DocumentDate) })
		for x := 0; x < len(g); x++ {
			var near []int
			a := all[g[x]]
			for y := x + 1; y < len(g) && all[g[y]].DocumentDate.Sub(*a.DocumentDate) <= amountWindow; y++ {
				// Two numbered documents with different numbers are two.
				if !numberedApart(a.Reference, all[g[y]].Reference) {
					near = append(near, g[y])
				}
			}
			if len(near)+1 > maxShared {
				continue
			}
			for _, y := range near {
				add(a, all[y], SameAmount)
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
	for _, r := range p.Reasons {
		switch r {
		case SameFile:
			if p.Keep.SupplierID == nil || p.Drop.SupplierID == nil || *p.Keep.SupplierID == *p.Drop.SupplierID {
				return true
			}
		case SameReference:
			if p.Keep.HasTotal() && p.Drop.HasTotal() && p.Keep.Currency == p.Drop.Currency && p.Keep.Owed() == p.Drop.Owed() {
				return true
			}
		}
	}
	return false
}

var reasonOrder = map[Reason]int{SameFile: 0, SameReference: 1, SameAmount: 2}

// DedupeStore reads stored documents as dedupe compares them. Every call
// runs in the caller's tenant transaction.
type DedupeStore interface {
	// DedupeCandidates are the documents holding one of the files (by
	// sha256, theirs or their purchase order receiving's) or of one of
	// the suppliers; read by index.
	DedupeCandidates(ctx context.Context, files, supplierIDs []string) ([]Stored, error)
	// AllStored are all the shop's documents, for the duplicates list.
	AllStored(ctx context.Context) ([]Stored, error)
}

// ReceivingLinker makes a document already stored the invoice of a
// purchase order's receiving, when the order's invoice uploaded is a file
// the shop has already (mailed or uploaded before).
type ReceivingLinker interface {
	// AdoptReceiving links the draft id to the receiving, and fills its
	// supplier and delivery when it has none. Its own files of the
	// receiving's content (sha256) go: the receiving keeps that file. It
	// returns them; their stored files are the caller's to delete. A
	// document that is not a draft, or has a receiving, is ErrNotDraft.
	AdoptReceiving(ctx context.Context, id, receivingID string, supplierID, deliveryID *string, sha256 string) ([]Attachment, error)
}
