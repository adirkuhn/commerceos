package statements

import (
	"sort"
	"time"
)

// Buckets is how many age brackets the ageing has: 0-30, 31-60, 61-90
// and over 90 days.
const Buckets = 4

// OpenItem is a document with money still open on a date: an invoice a
// customer owes (positive; below zero when owed back) or a purchase the
// shop owes a supplier.
type OpenItem struct {
	DocumentID   string
	DocumentType string
	Number       string
	PartyID      string
	PartyName    string
	Date         time.Time
	DueDate      *time.Time
	Open         int64
}

// AgedItem is an open item with its age in days and bracket.
type AgedItem struct {
	OpenItem
	Days   int
	Bucket int
}

// PartyAgeing is one customer's or supplier's open items.
type PartyAgeing struct {
	PartyID string
	Name    string
	Buckets [Buckets]int64
	Total   int64
	Items   []AgedItem
}

// Ageing is what is open per party on a date, by age.
type Ageing struct {
	Date    time.Time
	Parties []PartyAgeing
	Totals  [Buckets]int64
	Total   int64
}

// BucketOf is the bracket of a document days old.
func BucketOf(days int) int {
	switch {
	case days <= 30:
		return 0
	case days <= 60:
		return 1
	case days <= 90:
		return 2
	}
	return 3
}

// Age sorts the items open on asOf into brackets by the age of the
// document, per party (by name), oldest document first. Settled items
// and documents dated after asOf are left out.
func Age(asOf time.Time, items []OpenItem) Ageing {
	out := Ageing{Date: asOf}
	at := map[string]int{}
	for _, it := range items {
		if it.Open == 0 || it.Date.After(asOf) {
			continue
		}
		days := int(asOf.Sub(it.Date).Hours() / 24)
		aged := AgedItem{OpenItem: it, Days: days, Bucket: BucketOf(days)}
		p, ok := at[it.PartyID]
		if !ok {
			p = len(out.Parties)
			at[it.PartyID] = p
			out.Parties = append(out.Parties, PartyAgeing{PartyID: it.PartyID, Name: it.PartyName})
		}
		party := &out.Parties[p]
		party.Items = append(party.Items, aged)
		party.Buckets[aged.Bucket] += it.Open
		party.Total += it.Open
		out.Totals[aged.Bucket] += it.Open
		out.Total += it.Open
	}
	for i := range out.Parties {
		sort.SliceStable(out.Parties[i].Items, func(a, b int) bool {
			x, y := out.Parties[i].Items[a], out.Parties[i].Items[b]
			if !x.Date.Equal(y.Date) {
				return x.Date.Before(y.Date)
			}
			return x.Number < y.Number
		})
	}
	sort.SliceStable(out.Parties, func(a, b int) bool {
		if out.Parties[a].Name != out.Parties[b].Name {
			return out.Parties[a].Name < out.Parties[b].Name
		}
		return out.Parties[a].PartyID < out.Parties[b].PartyID
	})
	return out
}
