// Package paydedupe finds a payment on a sales invoice or an incoming
// document recorded twice: once by one source (the bookkeeping import, an
// order rule, a bank match, typed in) and once by another. The same
// payment is the same amount on the same document, dated at most two
// days apart (a bank books a day or two after the payment was made).
//
// Two payments that each have their own bank transaction are never one:
// they are two part payments of an equal amount, each seen on the bank.
package paydedupe

import (
	"sort"
	"time"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/errs"
)

// Entities name payments in dedupe.Ref.
const (
	InvoiceEntity  = "invoice_payment"
	IncomingEntity = "incoming_payment"
)

// Sources a payment comes from. A payment matched with a bank
// transaction is SourceBank; one a source named in external_refs is that
// source's; any other was typed in (SourceManual).
const (
	SourceManual = "manual"
	SourceBank   = "bank"
	// SourceOrder: an order rule recorded the order's payment (the ref's
	// id is the order's).
	SourceOrder = "order"
	// SourceBookkeepingImport: the import of another bookkeeping app's
	// administration (connection: the administration; id: the payment's
	// there).
	SourceBookkeepingImport = "bookkeeping_import"
)

// WindowDays is how far apart two payments may be dated and still be one.
const WindowDays = 2

var (
	ErrMergeSame = errs.New("PAYMENT_MERGE_SAME", "a payment cannot be merged with itself")
	// ErrMergeDocuments: only two payments of one document are one.
	ErrMergeDocuments = errs.New("PAYMENT_MERGE_DOCUMENTS_DIFFER", "the payments pay different documents")
	ErrMergeAmounts   = errs.New("PAYMENT_MERGE_AMOUNTS_DIFFER", "the payments are of different amounts")
	ErrMergeDates     = errs.New("PAYMENT_MERGE_DATES_DIFFER", "the payments are dated more than two days apart")
	// ErrMergeBothBank: each was seen on the bank, so both were paid.
	ErrMergeBothBank = errs.New("PAYMENT_MERGE_BOTH_BANK", "both payments are matched with their own bank transaction: they are two payments; unmatch the wrong transaction first")
	// ErrMergeKeepBank: the payment matched with the bank is the one the
	// money is seen on; the other goes.
	ErrMergeKeepBank = errs.New("PAYMENT_MERGE_KEEP_BANK", "the payment to remove is matched with a bank transaction or booked on an account; keep that one and remove the other")
	// ErrMergeNotOverpaid: removing the payment would leave the document
	// owing; it is not paid twice.
	ErrMergeNotOverpaid = errs.New("PAYMENT_MERGE_NOT_OVERPAID", "the document is not paid more than it is owed by this amount; the payment is not recorded twice")
	ErrMergeLocked      = errs.New("PAYMENT_MERGE_LOCKED", "the payment to remove is booked in a closed year, a filed VAT period or before the books start; it cannot be removed")
)

// Payment is a stored payment as dedupe compares it.
type Payment struct {
	ID          string
	DocumentID  string
	PaidOn      time.Time
	AmountMinor int64
	// BankTransactionID is the bank transaction it is matched with; nil
	// for none.
	BankTransactionID *string
	// LedgerAccountID is the account it was booked on without the bank
	// (paid from a provider's balance, a loan); nil for none.
	LedgerAccountID *string
	// Refs are the ids sources gave it (external_refs: an order rule's
	// order, the bookkeeping import's payment).
	Refs      []dedupe.Ref
	CreatedAt time.Time
}

// Sources are the sources that delivered it, as its refs name them.
func (p Payment) Sources() []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range p.Refs {
		if !seen[r.Source] {
			seen[r.Source] = true
			out = append(out, r.Source)
		}
	}
	return out
}

// from says the source (on connection) delivered it already.
func (p Payment) from(source, connection string) bool {
	for _, r := range p.Refs {
		if r.Source == source && r.ConnectionID == connection {
			return true
		}
	}
	return false
}

// Source is where the payment came from, as the shop is told.
func (p Payment) Source() string {
	switch {
	case p.BankTransactionID != nil:
		return SourceBank
	case len(p.Refs) > 0:
		return p.Refs[0].Source
	}
	return SourceManual
}

func (p Payment) banked() bool { return p.BankTransactionID != nil }

// Candidate is a payment a source is about to record on a document.
type Candidate struct {
	PaidOn      time.Time
	AmountMinor int64
	// BankTransactionID is the bank transaction it comes with; nil for
	// none.
	BankTransactionID *string
}

func days(a, b time.Time) int {
	d := dateOf(a).Sub(dateOf(b)) / (24 * time.Hour)
	if d < 0 {
		d = -d
	}
	return int(d)
}

func dateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// same says two payments of a document may be one: one amount, at most
// WindowDays apart, and not each with a bank transaction of its own.
func same(amountA, amountB int64, onA, onB time.Time, bankA, bankB *string) bool {
	if amountA != amountB || days(onA, onB) > WindowDays {
		return false
	}
	return bankA == nil || bankB == nil || *bankA == *bankB
}

// MatchExisting maps the candidates a source is about to record on one
// document to the document's stored payments they are: the same amount,
// dated at most WindowDays apart (the nearest date first), not each with
// its own bank transaction. A stored payment is claimed by one candidate
// only, so two equal part payments of one batch are both recorded when
// only one is stored.
func MatchExisting(stored []Payment, in []Candidate) []dedupe.Match {
	claimed := make([]bool, len(stored))
	var out []dedupe.Match
	for i, c := range in {
		best, bestDays := -1, WindowDays+1
		for j, p := range stored {
			if claimed[j] || !same(c.AmountMinor, p.AmountMinor, c.PaidOn, p.PaidOn, c.BankTransactionID, p.BankTransactionID) {
				continue
			}
			if d := days(c.PaidOn, p.PaidOn); d < bestDays {
				best, bestDays = j, d
			}
		}
		if best >= 0 {
			claimed[best] = true
			out = append(out, dedupe.Match{Index: i, ID: stored[best].ID})
		}
	}
	return out
}

// Existing is the stored payment of a document that the payment a source
// (ref: its source, connection and id) is about to record is, if any
// (MatchExisting): a payment that source delivered already under another
// id is not it, so a source never folds two of its own payments.
func Existing(stored []Payment, ref dedupe.Ref, c Candidate) (string, bool) {
	var others []Payment
	for _, p := range stored {
		if !p.from(ref.Source, ref.ConnectionID) {
			others = append(others, p)
		}
	}
	if m := MatchExisting(others, []Candidate{c}); len(m) == 1 {
		return m[0].ID, true
	}
	return "", false
}

// rank orders which of two payments a merge keeps: the one matched with
// the bank (the money is seen there), else one booked on an account,
// else one a source delivered, else the older.
func rank(p Payment) int {
	switch {
	case p.banked():
		return 3
	case p.LedgerAccountID != nil:
		return 2
	case len(p.Refs) > 0:
		return 1
	}
	return 0
}

func keepsOver(a, b Payment) bool {
	if ra, rb := rank(a), rank(b); ra != rb {
		return ra > rb
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.ID < b.ID
}

// Pair is a payment recorded twice on a document: Keep stays, Drop goes.
type Pair struct {
	Keep, Drop Payment
	// Reason: SameBank (one matched with the bank, one not) or
	// TwoSources (recorded by two sources).
	Reason string
}

const (
	ReasonBankAndRecorded = "bank_and_recorded"
	ReasonTwoSources      = "two_sources"
)

// Suspected lists the payments of one document recorded twice, when the
// document is paid more than it owes (owed and paid with the payments'
// sign): pairs of the same amount dated at most WindowDays apart, one
// matched with the bank and one not, or recorded by two different
// sources. Never two each with their own bank transaction, never two
// typed in by hand. Each payment is in one pair at most, and the pairs
// together remove no more than the document is overpaid.
func Suspected(owed, paid int64, payments []Payment) []Pair {
	excess := overpaid(owed, paid)
	if excess == 0 {
		return nil
	}
	ps := append([]Payment(nil), payments...)
	sort.Slice(ps, func(i, j int) bool {
		if !ps[i].PaidOn.Equal(ps[j].PaidOn) {
			return ps[i].PaidOn.Before(ps[j].PaidOn)
		}
		return ps[i].ID < ps[j].ID
	})
	used := map[string]bool{}
	var out []Pair
	for i, a := range ps {
		for _, b := range ps[i+1:] {
			if used[a.ID] || used[b.ID] || !same(a.AmountMinor, b.AmountMinor, a.PaidOn, b.PaidOn, a.BankTransactionID, b.BankTransactionID) {
				continue
			}
			reason := ""
			switch {
			case a.banked() != b.banked():
				reason = ReasonBankAndRecorded
			case a.banked() && b.banked():
				// One bank transaction matched twice to one document:
				// the match is the shop's to undo, not a merge.
				continue
			case a.Source() != b.Source():
				reason = ReasonTwoSources
			default:
				continue
			}
			if abs(a.AmountMinor) > excess {
				continue
			}
			keep, drop := a, b
			if keepsOver(b, a) {
				keep, drop = b, a
			}
			excess -= abs(a.AmountMinor)
			used[a.ID], used[b.ID] = true, true
			out = append(out, Pair{Keep: keep, Drop: drop, Reason: reason})
		}
	}
	return out
}

// overpaid is how much more than owed was paid, in the payments'
// direction; 0 when not overpaid. owed 0 (a document of nothing) counts
// any payment as overpaid.
func overpaid(owed, paid int64) int64 {
	switch {
	case owed > 0 && paid > owed:
		return paid - owed
	case owed < 0 && paid < owed:
		return owed - paid
	case owed == 0:
		return abs(paid)
	}
	return 0
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// CheckMerge allows removing drop as the payment keep recorded twice:
// one document, one amount, at most WindowDays apart, drop not the one
// matched with the bank, and the document (owed, paid: all its payments)
// overpaid by at least drop's amount, so removing it leaves the document
// paid, not owing. Locks are the caller's check.
func CheckMerge(keep, drop Payment, owed, paid int64) error {
	switch {
	case keep.ID == drop.ID:
		return ErrMergeSame
	case keep.DocumentID != drop.DocumentID:
		return ErrMergeDocuments
	case keep.AmountMinor != drop.AmountMinor:
		return ErrMergeAmounts
	case days(keep.PaidOn, drop.PaidOn) > WindowDays:
		return ErrMergeDates
	case keep.banked() && drop.banked() && *keep.BankTransactionID != *drop.BankTransactionID:
		return ErrMergeBothBank
	case drop.banked() && !keep.banked(),
		// Booked on an account (paid elsewhere): removing it for one
		// waiting for its bank transaction takes the payment out of the
		// books.
		drop.LedgerAccountID != nil && !keep.banked() && keep.LedgerAccountID == nil:
		return ErrMergeKeepBank
	case overpaid(owed, paid) < abs(drop.AmountMinor) || (drop.AmountMinor > 0) != (paid > owed):
		return ErrMergeNotOverpaid
	}
	return nil
}
