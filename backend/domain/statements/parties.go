package statements

import (
	"sort"
	"time"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
)

// PartySide is whose figures a party report lists: revenue per customer
// or costs per supplier.
type PartySide string

const (
	CustomerRevenue PartySide = "customers"
	SupplierCosts   PartySide = "suppliers"
)

// PartyDocument is what one document added to a party's figure. Type and
// ID name the document the entries were posted from; an entry made by
// hand, or a reversal of one dated before the period, is named as the
// journal entry itself ("journal_entry").
type PartyDocument struct {
	Type   string
	ID     string
	Date   time.Time
	Amount int64
}

// PartyTotal is one customer's revenue or one supplier's costs, without
// VAT, with the documents it came from.
type PartyTotal struct {
	PartyID   string
	Name      string
	Amount    int64
	Documents []PartyDocument
}

// PartyReport lists the parties, largest first.
type PartyReport struct {
	Side    PartySide
	Range   Range
	Parties []PartyTotal
	Total   int64
}

// countsForParty says whether a line adds to what an entry earned from or
// spent with its party: not the party's own debtors or creditors line,
// not VAT, not cash or bank, not the suspense account a payment typed in
// by hand goes through. So an invoice counts its turnover and a purchase
// its costs (or the stock and goods-received lines), and a payment counts
// nothing.
func countsForParty(a ledger.Account, ok bool) bool {
	if !ok {
		return false
	}
	switch a.Role {
	case ledger.RoleDebtors, ledger.RoleCreditors, ledger.RoleVATPayable, ledger.RoleInputVAT, ledger.RoleSuspense:
		return false
	}
	return a.Type != ledger.LiquidAssets
}

func partyOf(e journal.Entry, side PartySide) string {
	for _, l := range e.Lines {
		if side == CustomerRevenue && l.CustomerID != nil {
			return *l.CustomerID
		}
		if side == SupplierCosts && l.SupplierID != nil {
			return *l.SupplierID
		}
	}
	return ""
}

// NewPartyReport adds up the entries of r per customer (credits on the
// counted lines, so revenue shows positive) or per supplier (debits, so
// costs show positive). An entry belongs to the party its debtors or
// creditors line names; reversals take back what they reverse.
func NewPartyReport(side PartySide, r Range, chart []ledger.Account, entries []journal.Entry) PartyReport {
	byID := map[string]ledger.Account{}
	for _, a := range chart {
		byID[a.ID] = a
	}
	source := map[string]journal.Source{}
	for _, e := range entries {
		if e.Source != nil {
			source[e.ID] = *e.Source
		}
	}
	type docKey struct{ typ, id string }
	parties := map[string]*PartyTotal{}
	docs := map[string]map[docKey]*PartyDocument{}
	out := PartyReport{Side: side, Range: r}
	for _, e := range entries {
		party := partyOf(e, side)
		if party == "" {
			continue
		}
		var amount int64
		for _, l := range e.Lines {
			a, ok := byID[l.AccountID]
			if countsForParty(a, ok) {
				amount += l.AmountMinor
			}
		}
		if side == CustomerRevenue {
			amount = -amount
		}
		if amount == 0 {
			continue
		}
		key := docKey{"journal_entry", e.ID}
		if s, ok := source[e.ID]; ok {
			key = docKey{s.Type, s.ID}
		} else if s, ok := source[e.ReversesID]; ok && e.ReversesID != "" {
			key = docKey{s.Type, s.ID}
		}
		p, ok := parties[party]
		if !ok {
			p = &PartyTotal{PartyID: party}
			parties[party] = p
			docs[party] = map[docKey]*PartyDocument{}
		}
		d, ok := docs[party][key]
		if !ok {
			d = &PartyDocument{Type: key.typ, ID: key.id, Date: e.Date}
			docs[party][key] = d
		}
		d.Amount += amount
		p.Amount += amount
		out.Total += amount
	}
	for id, p := range parties {
		for _, d := range docs[id] {
			if d.Amount != 0 {
				p.Documents = append(p.Documents, *d)
			}
		}
		sort.Slice(p.Documents, func(i, j int) bool {
			a, b := p.Documents[i], p.Documents[j]
			if !a.Date.Equal(b.Date) {
				return a.Date.Before(b.Date)
			}
			return a.ID < b.ID
		})
		if p.Amount != 0 || len(p.Documents) > 0 {
			out.Parties = append(out.Parties, *p)
		}
	}
	sort.Slice(out.Parties, func(i, j int) bool {
		a, b := out.Parties[i], out.Parties[j]
		if a.Amount != b.Amount {
			return a.Amount > b.Amount
		}
		return a.PartyID < b.PartyID
	})
	return out
}

// Named sets each party's name from names (by id).
func (p *PartyReport) Named(names map[string]string) {
	for i := range p.Parties {
		p.Parties[i].Name = names[p.Parties[i].PartyID]
	}
}
