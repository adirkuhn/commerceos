package banking

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/errs"
)

// One real-world bank transaction can reach an account from more than one
// source: a bookkeeping import or a hand-typed row, a statement file, a
// live connection. Each source keys its rows its own way, so the keys
// alone do not see the overlap. Before storing a row, an import looks for
// the same transaction already stored from another source and adopts it:
// the stored row gains the new source's key (so later runs of that source
// skip it) and keeps its payments, allocations and import links.

var (
	ErrMergeSame        = errs.New("BANK_MERGE_SAME", "a transaction cannot be merged with itself")
	ErrMergeMismatch    = errs.New("BANK_MERGE_MISMATCH", "only two transactions on the same account, with the same amount and at most two days apart, can be merged")
	ErrMergeBothMatched = errs.New("BANK_MERGE_BOTH_MATCHED", "both transactions are matched; undo the matches of one of them first")
)

// AdoptedByBookkeepingImport names a bookkeeping import as the source
// that adopted a row (it keeps its own link to the row, not a key here).
const AdoptedByBookkeepingImport = "bookkeeping_import"

// MatchDays is how far apart two sources may date the same transaction.
const MatchDays = 2

// similarEnough is the share of the shorter text's words the other text
// must have for two rows without a shared counterparty IBAN to match.
const similarEnough = 0.5

// Adoption is an incoming row that is a transaction already on the
// account: instead of being added, the stored row takes its key.
type Adoption struct {
	TransactionID string
	Incoming      Transaction
}

// Span is what an account already holds: its first and last booking days
// (nil without transactions) and how many there are.
type Span struct {
	First, Last *time.Time
	Count       int
}

// Overlap is the part of from..to an account already has transactions
// in; nil when none.
func (s Span) Overlap(from, to time.Time) *Period {
	if s.First == nil || s.Last == nil || s.Last.Before(dateOf(from)) || s.First.After(dateOf(to)) {
		return nil
	}
	p := Period{From: dateOf(from), To: dateOf(to)}
	if s.First.After(p.From) {
		p.From = *s.First
	}
	if s.Last.Before(p.To) {
		p.To = *s.Last
	}
	return &p
}

// Period is a range of booking days, both ends included.
type Period struct{ From, To time.Time }

// DuplicatePair is two rows that look like one transaction stored twice,
// with the one to keep: the matched one, else the one stored first.
type DuplicatePair struct {
	Keep, Drop Transaction
}

// pairing is how well an incoming row fits a stored one.
type pairing struct {
	in, ex  int
	days    int
	iban    bool
	similar float64
}

// SameFeed says two rows came the same way: from the same source and, for
// statement files, in the same format, for live connections, through the
// same provider. Rows of one feed are never one transaction (that feed's
// keys tell its own repeats apart), while a CSV export and a CAMT or MT940
// statement of the same days, or Revolut's API and Enable Banking reading
// the same account, are two feeds telling the same transactions. A
// connection's row read before providers were recorded ("") is another
// feed than any provider's.
func SameFeed(a, b Transaction) bool {
	if a.Source != b.Source {
		return false
	}
	switch a.Source {
	case SourceFile:
		return a.Format == b.Format
	case SourceAPI:
		return a.Provider == b.Provider
	}
	return true
}

// fits reports whether a and b can be one transaction, and how well:
// same account, same amount, booked at most MatchDays apart, and the same
// counterparty IBAN when both name one, else texts alike.
func fits(a, b Transaction) (pairing, bool) {
	if a.AccountID != b.AccountID || a.AmountMinor != b.AmountMinor || SameFeed(a, b) || a.PayoutOf != nil || b.PayoutOf != nil {
		return pairing{}, false
	}
	days := int(dateOf(a.BookingDate).Sub(dateOf(b.BookingDate)).Hours() / 24)
	if days < 0 {
		days = -days
	}
	if days > MatchDays {
		return pairing{}, false
	}
	p := pairing{days: days}
	if a.CounterpartyIBAN != "" && b.CounterpartyIBAN != "" {
		if a.CounterpartyIBAN != b.CounterpartyIBAN {
			return pairing{}, false
		}
		p.iban = true
		return p, true
	}
	p.similar = Similarity(a.CounterpartyName+" "+a.Description, b.CounterpartyName+" "+b.Description)
	return p, p.similar >= similarEnough
}

// Similarity is the share of the shorter text's words found in the other
// (case and punctuation ignored; a word cut short, as banks do, matches
// the whole word). Words under three letters do not count; 0 when either
// text has none.
func Similarity(a, b string) float64 {
	wa, wb := words(a), words(b)
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	if len(wa) > len(wb) {
		wa, wb = wb, wa
	}
	found := 0
	for _, w := range wa {
		for _, o := range wb {
			if w == o || (len(w) < len(o) && strings.HasPrefix(o, w)) || (len(o) < len(w) && strings.HasPrefix(w, o)) {
				found++
				break
			}
		}
	}
	return float64(found) / float64(len(wa))
}

func words(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) < 3 || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// pairUp pairs rows of a with rows of b, each row at most once, best
// fits first: closest booking day, then a shared IBAN, then the most
// alike texts, then the order the rows came in.
func pairUp(a, b []Transaction, same bool) []pairing {
	var all []pairing
	for i := range a {
		for j := range b {
			if same && j <= i {
				continue
			}
			if p, ok := fits(a[i], b[j]); ok {
				p.in, p.ex = i, j
				all = append(all, p)
			}
		}
	}
	sort.SliceStable(all, func(x, y int) bool {
		p, q := all[x], all[y]
		switch {
		case p.days != q.days:
			return p.days < q.days
		case p.iban != q.iban:
			return p.iban
		case p.similar != q.similar:
			return p.similar > q.similar
		case p.in != q.in:
			return p.in < q.in
		}
		return p.ex < q.ex
	})
	usedA, usedB := map[int]bool{}, map[int]bool{}
	var out []pairing
	for _, p := range all {
		if same {
			if usedA[p.in] || usedA[p.ex] {
				continue
			}
			usedA[p.in], usedA[p.ex] = true, true
		} else {
			if usedA[p.in] || usedB[p.ex] {
				continue
			}
			usedA[p.in], usedB[p.ex] = true, true
		}
		out = append(out, p)
	}
	return out
}

// MatchExisting finds which incoming rows are transactions already
// stored from another source (see fits), one to one: a stored row is
// claimed once, so of two equal incoming rows only one adopts it and the
// other is added. existing are the stored rows the incoming source has not
// delivered yet.
func MatchExisting(incoming, existing []Transaction) []dedupe.Match {
	var out []dedupe.Match
	for _, p := range pairUp(incoming, existing, false) {
		out = append(out, dedupe.Match{Index: p.in, ID: existing[p.ex].ID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

// SuspectedDuplicates pairs an account's rows that look like one
// transaction stored from two sources (the rule MatchExisting adopts on),
// each row in one pair at most. Rows from one source are never paired:
// two equal rows from the same statement can be genuine repeats.
func SuspectedDuplicates(rows []Transaction) []DuplicatePair {
	var out []DuplicatePair
	for _, p := range pairUp(rows, rows, true) {
		out = append(out, keepOf(rows[p.in], rows[p.ex]))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Keep.BookingDate.Equal(out[j].Keep.BookingDate) {
			return out[i].Keep.BookingDate.After(out[j].Keep.BookingDate)
		}
		return out[i].Keep.ID < out[j].Keep.ID
	})
	return out
}

// keepOf orders a pair: the matched row is kept (its payments and
// allocations stay put), else the one stored first.
func keepOf(a, b Transaction) DuplicatePair {
	switch {
	case a.LinkedMinor != 0 && b.LinkedMinor == 0:
		return DuplicatePair{Keep: a, Drop: b}
	case b.LinkedMinor != 0 && a.LinkedMinor == 0:
		return DuplicatePair{Keep: b, Drop: a}
	case b.CreatedAt.Before(a.CreatedAt):
		return DuplicatePair{Keep: b, Drop: a}
	}
	return DuplicatePair{Keep: a, Drop: b}
}

// CheckMerge allows folding drop into keep: two rows of one account with
// the same amount at most MatchDays apart, not both matched (their
// matches would then pay more than the transaction).
func CheckMerge(keep, drop Transaction) error {
	if keep.ID == drop.ID {
		return ErrMergeSame
	}
	days := dateOf(keep.BookingDate).Sub(dateOf(drop.BookingDate)).Hours() / 24
	if keep.AccountID != drop.AccountID || keep.AmountMinor != drop.AmountMinor || days > MatchDays || days < -MatchDays ||
		keep.PayoutOf != nil || drop.PayoutOf != nil {
		return ErrMergeMismatch
	}
	if keep.LinkedMinor != 0 && drop.LinkedMinor != 0 {
		return ErrMergeBothMatched
	}
	return nil
}

// SourceRepository keeps which sources delivered a transaction and finds
// rows stored from more than one. Every call runs in the caller's tenant
// transaction.
type SourceRepository interface {
	// KnownKeys are those of keys some row of the account already has:
	// its own, or one a source gave it on adopting it.
	KnownKeys(ctx context.Context, accountID string, keys []string) (map[string]bool, error)
	// Unclaimed are the account's rows booked from..to that a row of
	// feed (its Source, Format and Provider) could adopt: from another
	// feed (see SameFeed), not a provider's fee, and not given a key by
	// that feed yet (for a bookkeeping import: not linked by one). Rows
	// from a statement file carry their Format, rows from a live
	// connection their Provider.
	Unclaimed(ctx context.Context, accountID string, feed Transaction, from, to time.Time) ([]Transaction, error)
	// SuspectRows are the account's rows with a row of another source of
	// the same amount at most MatchDays away.
	SuspectRows(ctx context.Context, accountID string) ([]Transaction, error)
	// Merge moves drop's payments, allocations, provider fee, import
	// links and source keys (its own one included) onto keep, then
	// deletes drop.
	Merge(ctx context.Context, keep, drop Transaction) error
	// Span is what the account already holds.
	Span(ctx context.Context, accountID string) (Span, error)
}
