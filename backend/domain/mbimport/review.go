package mbimport

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Party kinds: what a Moneybird contact becomes here.
const (
	PartyCustomer = "customer"
	PartySupplier = "supplier"
)

// ValidPartyKind is true for a customer or supplier.
func ValidPartyKind(kind string) bool { return kind == PartyCustomer || kind == PartySupplier }

// Decision is what the owner chose for a contact held for review.
type Decision string

const (
	// DecideMerge takes the contact in as the record it was held against.
	DecideMerge Decision = "merge"
	// DecideCreate takes it in as a new record.
	DecideCreate Decision = "create"
)

var (
	ErrBadDecision   = errs.New("MONEYBIRD_IMPORT_BAD_DECISION", "choose merge or create")
	ErrReviewDecided = errs.New("MONEYBIRD_IMPORT_REVIEW_DECIDED", "this contact was already decided")
	// ErrNeedsReview holds a contact, and the documents that name it, until
	// the owner decides whether it is a record already here.
	ErrNeedsReview = errs.New("MONEYBIRD_IMPORT_NEEDS_REVIEW", "a customer or supplier with the same name is already here; choose merge or create, then run the import again")
)

// Review is a contact with only the same company name as a record here:
// it is neither merged nor added until the owner decides.
type Review struct {
	Kind        string
	SourceID    ID
	CandidateID string
	// Party is the contact as Moneybird had it, so the decision can be
	// carried out without reading Moneybird again.
	Party     Party
	Decision  Decision
	CreatedAt time.Time
	DecidedAt *time.Time
}

func NewReview(kind string, source ID, candidate string, p Party, now time.Time) Review {
	return Review{Kind: kind, SourceID: source, CandidateID: candidate, Party: p, CreatedAt: now}
}

// Pending is true until decided.
func (r *Review) Pending() bool { return r.Decision == "" }

// Decide records the owner's choice, once.
func (r *Review) Decide(d Decision, now time.Time) error {
	if d != DecideMerge && d != DecideCreate {
		return ErrBadDecision
	}
	if !r.Pending() {
		return ErrReviewDecided
	}
	r.Decision, r.DecidedAt = d, &now
	return nil
}

// Summary counts what an administration's contacts became: merged into a
// record already here, added new, or waiting for a decision.
type Summary struct {
	Merged   int
	Created  int
	ToReview int
}
