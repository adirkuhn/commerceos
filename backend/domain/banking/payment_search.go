package banking

import (
	"context"
	"sort"
	"time"
)

// FoundTransaction is a transaction found for a document's payment, with
// the name of the account it is on.
type FoundTransaction struct {
	Transaction
	AccountName string
	// BookedOn is the first open day, when the transaction's date is in a
	// closed year or a filed VAT period: a match's payment keeps the
	// transaction's date but is booked on that day. Nil on an open day.
	BookedOn *time.Time
}

// TransactionSuggestion is a transaction a document's payment might be,
// with how well it fits and why: the bank side's Suggestion turned round.
type TransactionSuggestion struct {
	FoundTransaction
	Score   int
	Reasons []Reason
	// Best marks the one transaction that clearly stands out.
	Best bool
}

// Mentions are the texts a transaction names the document by, as
// alnumUpper keeps them: its number, its reference and its RF reference,
// each long enough to say something.
func (c Candidate) Mentions() []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range []string{c.Number, c.Reference, c.RF} {
		if n := alnumUpper(s); len([]rune(n)) >= 4 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// SuggestTransactions ranks the transactions c's payment might be, best
// first, at most limit, scored as Suggest scores documents: what is still
// open of a transaction is what can pay c, money in for a sales invoice
// or a supplier's refund, money out for an incoming document or a refund
// to a customer.
func SuggestTransactions(c Candidate, ts []FoundTransaction, limit int) []TransactionSuggestion {
	type scored struct {
		t FoundTransaction
		s Suggestion
	}
	var list []scored
	for _, ft := range ts {
		t := ft.Transaction
		t.AmountMinor = ft.OpenMinor()
		if t.AmountMinor == 0 || (t.AmountMinor > 0) != c.MoneyIn() || c.OpenMinor <= 0 {
			continue
		}
		text := alnumUpper(t.Description + " " + t.BankReference)
		rfs := map[string]bool{}
		for _, rf := range FindRFs(t.Description + " " + t.BankReference) {
			rfs[rf] = true
		}
		if s := score(t, c, text, rfs); s.Score >= minScore {
			list = append(list, scored{ft, s})
		}
	}
	// As Suggest: the strongest first, then the most points; then the
	// nearest the document's dates, the newest.
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if sa, sb := a.s.strength(), b.s.strength(); sa != sb {
			return sa > sb
		}
		if a.s.Score != b.s.Score {
			return a.s.Score > b.s.Score
		}
		da, oka := c.daysFrom(a.t.BookingDate)
		db, okb := c.daysFrom(b.t.BookingDate)
		if oka && okb && da != db {
			return da < db
		}
		return a.t.BookingDate.After(b.t.BookingDate)
	})
	ranked := make([]Suggestion, len(list))
	for i, x := range list {
		ranked[i] = x.s
	}
	best := clearBest(ranked)
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	out := make([]TransactionSuggestion, len(list))
	for i, x := range list {
		out[i] = TransactionSuggestion{FoundTransaction: x.t, Score: x.s.Score, Reasons: x.s.Reasons, Best: i == best}
	}
	return out
}

// PaymentFilter narrows the transactions searched for a document's
// payment.
type PaymentFilter struct {
	// Currency keeps to the accounts in the document's currency.
	Currency string
	// MoneyIn keeps to money in (true) or money out.
	MoneyIn bool
	// AmountMin and AmountMax bound the amount, as a positive amount.
	AmountMin, AmountMax *int64
	From, To             *time.Time
	// Text is found in the counterparty, its IBAN, the description or the
	// bank's reference, whatever the case, spacing or punctuation.
	Text    string
	Page    int
	PerPage int
}

// LeadFilter asks for the open transactions a document's payment could
// be: those of its open amount, from the party's IBAN, or naming it.
type LeadFilter struct {
	Currency string
	MoneyIn  bool
	// AmountMinor is the document's open amount with the money's sign.
	AmountMinor int64
	IBAN        string
	// Mentions are Candidate.Mentions.
	Mentions []string
	Limit    int
}

// PaymentFinder searches all of the shop's transactions for a document's
// payment. Every call runs in the caller's tenant transaction.
type PaymentFinder interface {
	// FindTransactions lists the transactions f asks for, newest first,
	// matched or not, with how many there are in all.
	FindTransactions(ctx context.Context, f PaymentFilter) ([]FoundTransaction, int, error)
	// PaymentLeads are the not fully matched transactions f could find,
	// newest first, at most f.Limit.
	PaymentLeads(ctx context.Context, f LeadFilter) ([]FoundTransaction, error)
}

// MinSearchKey is the fewest letters and digits a text search needs:
// fewer have no trigram, and would read every transaction.
const MinSearchKey = 3

// SearchKey is text as a payment search compares it: letters and digits
// only, upper case ("2026-0042" and "2026 0042" are both "20260042"); ""
// when that leaves fewer than MinSearchKey, and the text then searches
// nothing (the other filters still apply).
func SearchKey(s string) string {
	k := alnumUpper(s)
	if len([]rune(k)) < MinSearchKey {
		return ""
	}
	return k
}
