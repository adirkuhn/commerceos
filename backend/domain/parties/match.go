package parties

import (
	"sort"

	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/suppliers"
)

type keyed struct {
	r Reason
	v string
}

// strongKeys are n's values that link a party of kind without asking.
func (n normal) strongKeys(kind Kind) []keyed {
	var out []keyed
	for _, k := range []keyed{{ByVAT, n.vat}, {ByKVK, n.kvk}, {ByIBAN, n.iban}, {ByEmail, n.email}} {
		if k.v != "" && k.r.strong(kind) {
			out = append(out, k)
		}
	}
	return out
}

// LookupKeys are the candidates' strong keys, as they compare, to read
// the parties that may be them (Store.ByKeys).
func LookupKeys(kind Kind, in []Candidate) (vats, kvks, ibans, emails []string) {
	seen := map[keyed]bool{}
	for _, c := range in {
		for _, k := range c.normal().strongKeys(kind) {
			if seen[k] {
				continue
			}
			seen[k] = true
			switch k.r {
			case ByVAT:
				vats = append(vats, k.v)
			case ByKVK:
				kvks = append(kvks, k.v)
			case ByIBAN:
				ibans = append(ibans, k.v)
			case ByEmail:
				emails = append(emails, k.v)
			}
		}
	}
	return vats, kvks, ibans, emails
}

// MatchExisting finds which candidates are a party already stored: the
// one stored party that shares a strong key with it (a VAT, KVK or IBAN
// number; a customer's email). It links none when:
//   - its keys point at two stored parties, or a key is held by two (those
//     are for the shop to merge first);
//   - the two have different VAT or KVK numbers (two companies);
//   - the stored party came from the candidate's own source already, under
//     another id: that source keeps them apart, so they may be two;
//   - the stored party was claimed by an earlier candidate of the batch:
//     two equal candidates are not folded onto one party.
func MatchExisting(kind Kind, in []Candidate, stored []Party) []dedupe.Match {
	norms := make([]normal, len(stored))
	holders := map[keyed][]int{}
	for i, p := range stored {
		norms[i] = p.normal()
		for _, k := range norms[i].strongKeys(kind) {
			holders[k] = append(holders[k], i)
		}
	}
	claimed := map[int]bool{}
	var out []dedupe.Match
	for ci, c := range in {
		n := c.normal()
		found, ambiguous := -1, false
		for _, k := range n.strongKeys(kind) {
			h := holders[k]
			switch {
			case len(h) == 0:
				continue
			case len(h) > 1, found >= 0 && found != h[0]:
				ambiguous = true
			}
			if ambiguous {
				break
			}
			found = h[0]
		}
		if ambiguous || found < 0 || claimed[found] || conflict(n, norms[found]) {
			continue
		}
		if c.ExternalID != "" && stored[found].from(c.Source, c.ConnectionID) {
			continue
		}
		claimed[found] = true
		out = append(out, dedupe.Match{Index: ci, ID: stored[found].ID})
	}
	return out
}

// maxShared is how many parties can share an email, an IBAN or a name at
// a postcode before it stops telling them apart: a bookkeeper's address,
// a payment provider's account, a shopping centre.
const maxShared = 3

// Pair is two stored parties that look like one: Keep is the one a merge
// keeps (the one stored first), Drop the one it removes.
type Pair struct {
	Keep, Drop Party
	Reasons    []Reason
	// Strong is a pair sharing a strong key; the others share a name at
	// one postcode only.
	Strong bool
}

func older(a, b Party) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.ID < b.ID
}

// Suspected lists the parties of kind that look stored twice, read-only:
// pairs sharing a VAT, KVK or IBAN number, an email, or a name at one
// postcode, unless their VAT or KVK numbers differ; and pairs of one name
// that have nothing else to compare (ByName). A key many parties share
// pairs each with the one stored first, not every two.
func Suspected(kind Kind, all []Party) []Pair {
	norms := make(map[string]normal, len(all))
	groups := map[keyed][]Party{}
	for _, p := range all {
		n := p.normal()
		norms[p.ID] = n
		keys := []keyed{{ByVAT, n.vat}, {ByKVK, n.kvk}, {ByIBAN, n.iban}, {ByEmail, n.email}}
		if n.name != "" && n.postcode != "" {
			keys = append(keys, keyed{ByNamePostcode, n.name + "|" + n.postcode})
		}
		for _, k := range keys {
			if k.v != "" {
				groups[k] = append(groups[k], p)
			}
		}
	}
	type pairKey struct{ keep, drop string }
	pairs := map[pairKey]*Pair{}
	var order []pairKey
	for k, g := range groups {
		if len(g) < 2 || (k.r == ByEmail || k.r == ByIBAN || k.r == ByNamePostcode) && len(g) > maxShared {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return older(g[i], g[j]) })
		for _, d := range g[1:] {
			pk := pairKey{g[0].ID, d.ID}
			p, ok := pairs[pk]
			if !ok {
				p = &Pair{Keep: g[0], Drop: d}
				pairs[pk] = p
				order = append(order, pk)
			}
			p.Reasons = append(p.Reasons, k.r)
			p.Strong = p.Strong || k.r.strong(kind)
		}
	}
	// A name alone proposes a pair only where nothing else can be
	// compared (ByName): the same name as it compares, legal form, case,
	// accents and punctuation aside, of three letters or more, held by
	// a few parties at most.
	names := map[string][]Party{}
	for _, p := range all {
		if n := norms[p.ID].name; n != "" {
			names[n] = append(names[n], p)
		}
	}
	for _, g := range names {
		if len(g) < 2 || len(g) > maxShared {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return older(g[i], g[j]) })
		for i := range g {
			for _, d := range g[i+1:] {
				if comparable(norms[g[i].ID], norms[d.ID]) {
					continue
				}
				pk := pairKey{g[i].ID, d.ID}
				pairs[pk] = &Pair{Keep: g[i], Drop: d, Reasons: []Reason{ByName}}
				order = append(order, pk)
			}
		}
	}
	out := make([]Pair, 0, len(order))
	for _, pk := range order {
		p := pairs[pk]
		if conflict(norms[p.Keep.ID], norms[p.Drop.ID]) {
			continue
		}
		sort.Slice(p.Reasons, func(i, j int) bool { return reasonOrder[p.Reasons[i]] < reasonOrder[p.Reasons[j]] })
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Strong != b.Strong {
			return a.Strong
		}
		if a.Keep.Name != b.Keep.Name {
			return a.Keep.Name < b.Keep.Name
		}
		if a.Keep.ID != b.Keep.ID {
			return a.Keep.ID < b.Keep.ID
		}
		return a.Drop.ID < b.Drop.ID
	})
	return out
}

// SameName are the stored parties a candidate not stored yet has the
// name of (ByName): the same name as it compares, nothing else they both
// have to compare, and with the candidate a few parties at most holding
// it. These are the pairs the duplicates list would propose on name once
// the candidate is stored, the one stored first first; except a stored
// party with a VAT number when the candidate has none: a party known by
// its VAT number is found by it, so a name alone would suggest another
// company of that name. Only a suggestion: a name alone never links
// (MatchExisting).
func SameName(c Candidate, stored []Party) []Party {
	n := c.normal()
	if n.name == "" {
		return nil
	}
	var holders []Party
	for _, p := range stored {
		if p.normal().name == n.name {
			holders = append(holders, p)
		}
	}
	if len(holders)+1 > maxShared {
		return nil
	}
	out := holders[:0]
	for _, p := range holders {
		pn := p.normal()
		if n.vat == "" && pn.vat != "" {
			continue
		}
		if !comparable(n, pn) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return older(out[i], out[j]) })
	return out
}

var reasonOrder = map[Reason]int{ByVAT: 0, ByKVK: 1, ByIBAN: 2, ByEmail: 3, ByNamePostcode: 4, ByName: 5}

// Ref names a stored party: its id and its shop.
type Ref struct{ ID, TenantID string }

// CheckPair allows merging drop into keep at all: two of one shop, not
// the same one. Parties of two shops are not found for each other: a
// super admin's merge runs past row-level security, so the shop is
// compared here too.
func CheckPair(kind Kind, keep, drop Ref) error {
	if keep.TenantID != drop.TenantID {
		if kind == Supplier {
			return suppliers.ErrSupplierNotFound
		}
		return customers.ErrCustomerNotFound
	}
	if keep.ID == drop.ID {
		return ErrMergeSame
	}
	return nil
}

// CheckMerge allows removing a party whose bookings are drop's: the
// merge posts each again naming the one kept, which only a document's
// entry in an open period can be. One named on an entry typed in by hand,
// or on one in a locked period, is kept instead.
func CheckMerge(kind Kind, keep, drop Ref, bookings []Booking, lock periods.Lock) error {
	if err := CheckPair(kind, keep, drop); err != nil {
		return err
	}
	for _, b := range bookings {
		if !b.Auto {
			return ErrMergeManual
		}
	}
	for _, b := range bookings {
		if lock.Locked(b.Date) {
			return ErrMergeLocked
		}
	}
	return nil
}

// Repost are the documents whose entries name the party merged away,
// each once, to be posted again naming the one kept.
func Repost(drop []Booking) []string {
	seen := map[string]bool{}
	var out []string
	for _, b := range drop {
		if !b.Auto || b.SourceType == "" {
			continue
		}
		k := b.SourceType + ":" + b.SourceID
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}
