package workflows

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// senderChecker says, in the caller's transaction, whether a sender
// identity may be picked (application/senders.Checker).
type senderChecker interface {
	Usable(ctx context.Context, id *string) error
}

// WithSenders checks the sender identities picked for a workflow.
// Without it none can be picked.
func (s *Service) WithSenders(c senderChecker) *Service {
	s.senders = c
	return s
}

// SetSenderIdentity picks the sender identity the workflow's documents go
// out as unless they pick their own; nil is the company profile. Issued
// invoices and final quotes keep the sender they went out with.
func (s *Service) SetSenderIdentity(ctx context.Context, id string, identityID *string) (*workflows.Workflow, error) {
	if identityID != nil && *identityID == "" {
		identityID = nil
	}
	var w *workflows.Workflow
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if identityID != nil && s.senders == nil {
			return senders.ErrNotFound
		}
		var err error
		if w, err = s.repo.Get(ctx, id); err != nil {
			return err
		}
		before := w.SenderIdentityID
		if sameID(before, identityID) {
			return nil
		}
		if s.senders != nil {
			if err := s.senders.Usable(ctx, identityID); err != nil {
				return err
			}
		}
		w.SenderIdentityID, w.UpdatedAt = identityID, s.now()
		if err := s.repo.Update(ctx, w); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.WorkflowUpdated, w.ID, eventrecord.NewChanges().
			Set("sender_identity_id", before, identityID))
	})
	if err != nil {
		return nil, fmt.Errorf("setWorkflowSenderIdentity: %w", err)
	}
	return w, nil
}

func sameID(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
