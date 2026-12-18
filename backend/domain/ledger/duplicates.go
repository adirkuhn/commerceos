package ledger

import (
	"sort"
	"strings"
	"unicode"
)

// Why two accounts of a chart may be one (an import that added an account
// the chart scheme had already).
const (
	DuplicateSameName     = "same_name"
	DuplicateSameTaxonomy = "same_taxonomy"
)

// DuplicatePair is two accounts of the chart that look like one. One that
// nothing booked or issued names may be merged into the other
// (CheckMerge, MergePlan); otherwise their entries stay where they were
// booked (the journal is append-only): the shop books on one from now on
// and archives the other.
type DuplicatePair struct {
	A, B    Account
	Reasons []string
}

func nameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SuspectedDuplicates lists the pairs of accounts of one type that share
// a name (as names compare: letters and digits, any case) or an RGS code
// two accounts alone share (more share one when a shop splits an RGS
// code on purpose, as for several bank accounts). Accounts the books rely
// on (with a role) and archived ones are paired too: the list is to read.
// A is the lower number.
func SuspectedDuplicates(chart []Account) []DuplicatePair {
	type key struct{ a, b string }
	byID := map[string]Account{}
	reasons := map[key][]string{}
	add := func(x, y Account, reason string) {
		if x.Code > y.Code || (x.Code == y.Code && x.ID > y.ID) {
			x, y = y, x
		}
		k := key{x.ID, y.ID}
		byID[x.ID], byID[y.ID] = x, y
		reasons[k] = append(reasons[k], reason)
	}
	group := func(keyOf func(Account) string, reason string, most int) {
		by := map[string][]Account{}
		for _, a := range chart {
			if k := keyOf(a); k != "" {
				by[string(a.Type)+"|"+k] = append(by[string(a.Type)+"|"+k], a)
			}
		}
		for _, as := range by {
			if len(as) < 2 || (most > 0 && len(as) > most) {
				continue
			}
			for i := range as {
				for j := i + 1; j < len(as); j++ {
					add(as[i], as[j], reason)
				}
			}
		}
	}
	group(func(a Account) string { return nameKey(a.Name) }, DuplicateSameName, 0)
	group(func(a Account) string { return strings.ToUpper(strings.TrimSpace(a.Taxonomy)) }, DuplicateSameTaxonomy, 2)
	out := make([]DuplicatePair, 0, len(reasons))
	for k, rs := range reasons {
		out = append(out, DuplicatePair{A: byID[k.a], B: byID[k.b], Reasons: rs})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].A.Code != out[j].A.Code {
			return out[i].A.Code < out[j].A.Code
		}
		return out[i].B.Code < out[j].B.Code
	})
	return out
}
