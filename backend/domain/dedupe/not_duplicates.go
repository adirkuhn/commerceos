package dedupe

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Kinds of record whose pairs the shop can mark as not duplicates. Each
// kind's own list of suspected duplicates leaves out the marked pairs.
const (
	EntityIncomingDocument = "incoming_document"
)

// ErrNotDuplicateSame: a record cannot be marked as not a duplicate of
// itself.
var ErrNotDuplicateSame = errs.New("NOT_DUPLICATE_SAME", "a record cannot be marked as not a duplicate of itself")

// Pair is two records of one kind, in a fixed order (the smaller id
// first), so the pair is the same whichever way round it was named.
type Pair struct{ A, B string }

// PairOf is the pair of a and b.
func PairOf(a, b string) Pair {
	if b < a {
		a, b = b, a
	}
	return Pair{A: a, B: b}
}

// NotDuplicates are the pairs of a kind of record the shop said are two
// different records.
type NotDuplicates map[Pair]bool

// Has tells whether the shop said a and b are two different records.
func (n NotDuplicates) Has(a, b string) bool { return n[PairOf(a, b)] }

// NotDuplicateStore keeps the pairs the shop marked as not duplicates (it
// clicked "Not a duplicate": keep both), so they are not suspected again.
// Every call runs in the caller's tenant transaction.
type NotDuplicateStore interface {
	// MarkNotDuplicate keeps the pair; marking it again changes nothing.
	MarkNotDuplicate(ctx context.Context, entity string, p Pair) error
	// NotDuplicates are the shop's marked pairs of entity.
	NotDuplicates(ctx context.Context, entity string) (NotDuplicates, error)
}
