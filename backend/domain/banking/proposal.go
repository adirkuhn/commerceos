package banking

import (
	"context"
	"sort"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrProposalNotFound = errs.New("BANK_PROPOSAL_NOT_FOUND", "proposed match not found")
	ErrProposalStale    = errs.New("BANK_PROPOSAL_STALE", "the proposed match no longer fits: the transaction or the document changed since; it was taken away")
)

// Proposal is a match the shop is asked to confirm: the one open sales
// invoice or incoming document an unmatched transaction clearly pays (see
// Propose). It books nothing until confirmed; confirming makes the match
// by hand. A rejected proposal is kept, so it is not made again.
type Proposal struct {
	ID            string
	TenantID      string
	TransactionID string
	Kind          Target
	TargetID      string
	// Reasons are why it was proposed, as they were when it was made.
	Reasons    []Reason
	RejectedAt *time.Time
	CreatedAt  time.Time
}

// Open reports whether the proposal still waits for the shop.
func (p Proposal) Open() bool { return p.RejectedAt == nil }

func (p Proposal) same(o Proposal) bool {
	return p.TransactionID == o.TransactionID && p.Kind == o.Kind && p.TargetID == o.TargetID
}

// ProposalView is an open proposal as the shop reviews it: with its
// transaction and what names the document.
type ProposalView struct {
	Proposal
	Transaction Transaction
	// Label is the invoice's number or the document's reference.
	Label     string
	PartyName string
}

// ProposalFilter narrows the open proposals.
type ProposalFilter struct {
	AccountID string
	Page      int
	PerPage   int
}

// Propose is the document t clearly pays, nil when none stands out. Only
// a transaction nothing is matched with yet gets one.
func Propose(t Transaction, cands []Candidate) *Suggestion {
	if t.AmountMinor == 0 || t.LinkedMinor != 0 {
		return nil
	}
	ranked := Suggest(t, cands, 0)
	if len(ranked) == 0 || !ranked[0].Best {
		return nil
	}
	return &ranked[0]
}

// PlanProposals works out which proposals to add and which open ones to
// drop for the transactions ts; candidates gives what each might pay.
// have are the proposals there are (open and rejected). A proposal the
// shop rejected is never made again, and a document is proposed for one
// transaction only: the earliest. An open proposal of ts that no longer
// stands is dropped; with every set (ts are all unmatched transactions)
// so is one of a transaction not in ts.
func PlanProposals(ts []Transaction, candidates func(Transaction) []Candidate, have []Proposal, every bool) (add []Proposal, drop []string) {
	looked := make(map[string]bool, len(ts))
	for _, t := range ts {
		looked[t.ID] = true
	}
	sorted := append([]Transaction(nil), ts...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].BookingDate.Equal(sorted[j].BookingDate) {
			return sorted[i].BookingDate.Before(sorted[j].BookingDate)
		}
		return sorted[i].ID < sorted[j].ID
	})

	want := map[string]Proposal{} // by transaction
	claimed := map[string]bool{}  // kind + target, held by another transaction's open proposal
	for _, p := range have {
		if p.Open() && !looked[p.TransactionID] && !every {
			claimed[string(p.Kind)+"|"+p.TargetID] = true
		}
	}
	rejected := func(p Proposal) bool {
		for _, h := range have {
			if !h.Open() && h.same(p) {
				return true
			}
		}
		return false
	}
	for _, t := range sorted {
		s := Propose(t, candidates(t))
		if s == nil {
			continue
		}
		p := Proposal{TenantID: t.TenantID, TransactionID: t.ID, Kind: s.Kind, TargetID: s.ID, Reasons: s.Reasons}
		key := string(p.Kind) + "|" + p.TargetID
		if claimed[key] || rejected(p) {
			continue
		}
		claimed[key] = true
		want[t.ID] = p
	}

	kept := map[string]bool{}
	for _, p := range have {
		if !p.Open() || (!looked[p.TransactionID] && !every) {
			continue
		}
		if w, ok := want[p.TransactionID]; ok && w.same(p) && !kept[p.TransactionID] {
			kept[p.TransactionID] = true
			continue
		}
		drop = append(drop, p.ID)
	}
	for _, t := range sorted {
		if w, ok := want[t.ID]; ok && !kept[t.ID] {
			add = append(add, w)
		}
	}
	return add, drop
}

// ProposalRepository keeps proposed matches. Every call runs in the
// caller's tenant transaction.
type ProposalRepository interface {
	// UnmatchedTransactions are the transactions nothing is matched with
	// yet, of every account.
	UnmatchedTransactions(ctx context.Context) ([]Transaction, error)
	// Proposals are all proposals there are, open and rejected (without
	// their reasons).
	Proposals(ctx context.Context) ([]Proposal, error)
	AddProposals(ctx context.Context, ps []Proposal) error
	DeleteProposals(ctx context.Context, ids []string) error
	// DropOpenProposals deletes the open proposals of a transaction, and
	// those of a document when targetID is set.
	DropOpenProposals(ctx context.Context, transactionID string, kind Target, targetID string) error
	GetProposal(ctx context.Context, id string) (*Proposal, error)
	RejectProposal(ctx context.Context, id string, at time.Time) error
	// ListOpenProposals are the open proposals of transactions still
	// unmatched, newest transaction first, with how many there are.
	ListOpenProposals(ctx context.Context, f ProposalFilter) ([]ProposalView, int, error)
}
