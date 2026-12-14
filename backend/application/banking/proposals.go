package banking

import (
	"context"
	"errors"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WithProposals lets the service propose matches for the shop to
// confirm; without it nothing is proposed.
func (s *Service) WithProposals(p banking.ProposalRepository) *Service {
	s.proposals = p
	return s
}

// ProposalRun is what one look for matches did.
type ProposalRun struct {
	// Checked is how many unmatched transactions were looked at.
	Checked int
	Added   int
	Dropped int
	// Open is how many proposals wait for the shop after it.
	Open int
}

// ConfirmResult is what confirming many proposals did: Skipped ones were
// gone or no longer fit (and are taken away).
type ConfirmResult struct {
	Confirmed int
	Skipped   int
}

// maxConfirm bounds one confirm-all.
const maxConfirm = 200

// candidatePool loads what transactions might pay once per currency.
type candidatePool struct {
	s    *Service
	ctx  context.Context
	byCC map[string][]banking.Candidate
	err  error
}

func (s *Service) newPool(ctx context.Context) *candidatePool {
	return &candidatePool{s: s, ctx: ctx, byCC: map[string][]banking.Candidate{}}
}

func (p *candidatePool) get(currency string) []banking.Candidate {
	if c, ok := p.byCC[currency]; ok || p.err != nil {
		return c
	}
	inv, err := p.s.invoiceCandidates(p.ctx, currency)
	if err != nil {
		p.err = err
		return nil
	}
	inc, err := p.s.incomingCandidates(p.ctx, currency)
	if err != nil {
		p.err = err
		return nil
	}
	p.byCC[currency] = append(inv, inc...)
	return p.byCC[currency]
}

// propose plans and stores proposals for ts (every: ts are all unmatched
// transactions of the shop) and records what changed.
func (s *Service) propose(ctx context.Context, ts []banking.Transaction, currency map[string]string, every bool, trigger string) (*ProposalRun, error) {
	run := &ProposalRun{Checked: len(ts)}
	have, err := s.proposals.Proposals(ctx)
	if err != nil {
		return nil, err
	}
	pool := s.newPool(ctx)
	add, drop := banking.PlanProposals(ts, func(t banking.Transaction) []banking.Candidate {
		return pool.get(currency[t.AccountID])
	}, have, every)
	if pool.err != nil {
		return nil, pool.err
	}
	now := s.now().UTC()
	for i := range add {
		add[i].TenantID, add[i].CreatedAt = tenant.IDFromContext(ctx), now
	}
	if err := s.proposals.DeleteProposals(ctx, drop); err != nil {
		return nil, err
	}
	if err := s.proposals.AddProposals(ctx, add); err != nil {
		return nil, err
	}
	run.Added, run.Dropped = len(add), len(drop)
	open := 0
	for _, p := range have {
		if p.Open() {
			open++
		}
	}
	run.Open = open - run.Dropped + run.Added
	if trigger == "import" && run.Added == 0 && run.Dropped == 0 {
		return run, nil
	}
	return run, eventrecord.Record(ctx, s.outbox, events.BankMatchProposalsUpdated, tenant.IDFromContext(ctx), eventrecord.Data{
		"trigger": trigger, "checked": run.Checked, "added": run.Added, "dropped": run.Dropped})
}

// proposeNew proposes matches for transactions just added to account a
// that nothing matched.
func (s *Service) proposeNew(ctx context.Context, a banking.Account, ts []banking.Transaction) error {
	if s.proposals == nil || len(ts) == 0 {
		return nil
	}
	_, err := s.propose(ctx, ts, map[string]string{a.ID: a.Currency}, false, "import")
	return err
}

// SearchProposals looks at every unmatched transaction of the shop for a
// match it clearly is, proposes those not proposed or rejected before,
// and takes away proposals that no longer fit. Candidates are read once
// per currency.
func (s *Service) SearchProposals(ctx context.Context) (*ProposalRun, error) {
	var out *ProposalRun
	err := s.run(ctx, "searchBankMatchProposals", func(ctx context.Context) error {
		if s.proposals == nil {
			out = &ProposalRun{}
			return nil
		}
		ts, err := s.proposals.UnmatchedTransactions(ctx)
		if err != nil {
			return err
		}
		accounts, err := s.repo.ListAccounts(ctx)
		if err != nil {
			return err
		}
		currency := make(map[string]string, len(accounts))
		for _, a := range accounts {
			currency[a.ID] = a.Currency
		}
		out, err = s.propose(ctx, ts, currency, true, "search")
		return err
	})
	return out, err
}

// ListProposals lists the proposals waiting for the shop.
func (s *Service) ListProposals(ctx context.Context, f banking.ProposalFilter) ([]banking.ProposalView, int, error) {
	var out []banking.ProposalView
	var total int
	err := s.run(ctx, "listBankMatchProposals", func(ctx context.Context) error {
		if s.proposals == nil {
			return nil
		}
		var err error
		out, total, err = s.proposals.ListOpenProposals(ctx, f)
		return err
	})
	return out, total, err
}

// ConfirmProposal makes the proposed match, as by hand. A proposal that
// no longer fits -- the transaction got matched, or the document's open
// amount is not the transaction's any more -- is taken away instead, and
// ErrProposalStale returned.
func (s *Service) ConfirmProposal(ctx context.Context, id string) (*Matches, error) {
	var out *Matches
	stale := false
	err := s.run(ctx, "confirmBankMatchProposal", func(ctx context.Context) error {
		p, err := s.openProposal(ctx, id)
		if err != nil {
			return err
		}
		t, err := s.match.LockTransaction(ctx, p.TransactionID)
		if err != nil {
			return err
		}
		amount, err := s.fit(ctx, t.OpenMinor(), p.Kind, p.TargetID)
		if t.LinkedMinor != 0 || isStale(err) || (err == nil && amount != abs(t.AmountMinor)) {
			stale = true
			return s.proposals.DeleteProposals(ctx, []string{p.ID})
		}
		if err != nil {
			return err
		}
		if p.Kind == banking.TargetInvoice {
			err = s.payInvoice(ctx, *t, p.TargetID, amount, banking.ViaManual)
		} else {
			err = s.payIncoming(ctx, *t, p.TargetID, amount, banking.ViaManual, nil)
		}
		if err != nil {
			return err
		}
		if err := eventrecord.Record(ctx, s.outbox, events.BankMatchProposalConfirmed, p.ID, eventrecord.Data{
			"transaction_id": t.ID, "target": string(p.Kind)}); err != nil {
			return err
		}
		out, err = s.matches(ctx, t.ID)
		return err
	})
	if err == nil && stale {
		return nil, banking.ErrProposalStale
	}
	return out, err
}

func isStale(err error) bool {
	return errors.Is(err, banking.ErrTargetNotOpen) || errors.Is(err, banking.ErrLinkSign) || errors.Is(err, banking.ErrLinkTooMuch)
}

func (s *Service) openProposal(ctx context.Context, id string) (*banking.Proposal, error) {
	if s.proposals == nil {
		return nil, banking.ErrProposalNotFound
	}
	p, err := s.proposals.GetProposal(ctx, id)
	if err != nil {
		return nil, err
	}
	if !p.Open() {
		return nil, banking.ErrProposalNotFound
	}
	return p, nil
}

// ConfirmProposals confirms each proposal on its own; one that is gone or
// no longer fits is skipped.
func (s *Service) ConfirmProposals(ctx context.Context, ids []string) (*ConfirmResult, error) {
	out := &ConfirmResult{}
	if len(ids) > maxConfirm {
		ids = ids[:maxConfirm]
	}
	for _, id := range ids {
		_, err := s.ConfirmProposal(ctx, id)
		switch {
		case err == nil:
			out.Confirmed++
		case errors.Is(err, banking.ErrProposalStale), errors.Is(err, banking.ErrProposalNotFound):
			out.Skipped++
		default:
			return out, err
		}
	}
	return out, nil
}

// RejectProposal turns a proposal down; it is not made again.
func (s *Service) RejectProposal(ctx context.Context, id string) error {
	return s.run(ctx, "rejectBankMatchProposal", func(ctx context.Context) error {
		p, err := s.openProposal(ctx, id)
		if err != nil {
			return err
		}
		if err := s.proposals.RejectProposal(ctx, id, s.now().UTC()); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.BankMatchProposalRejected, id, eventrecord.Data{
			"transaction_id": p.TransactionID, "target": string(p.Kind)})
	})
}

// dropProposals takes away the open proposals a new match makes stale:
// those of the transaction, and those of the document it pays (its open
// amount changed).
func (s *Service) dropProposals(ctx context.Context, transactionID string, kind banking.Target, targetID string) error {
	if s.proposals == nil {
		return nil
	}
	return s.proposals.DropOpenProposals(ctx, transactionID, kind, targetID)
}
