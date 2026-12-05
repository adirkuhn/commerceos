package invoices

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// senderChecker says, in the caller's transaction, whether a sender
// identity may be picked (application/senders.Checker).
type senderChecker interface {
	Usable(ctx context.Context, id *string) error
}

// WithSenders checks the sender identities picked for invoices. Without
// it none can be picked.
func (s *Service) WithSenders(c senderChecker) *Service {
	s.senders = c
	return s
}

// SetSenderIdentity picks the sender identity a draft goes out as; nil
// follows its workflow's. Issuing fixes it.
func (s *Service) SetSenderIdentity(ctx context.Context, id string, identityID *string) (*invoices.Invoice, error) {
	if identityID != nil && *identityID == "" {
		identityID = nil
	}
	var out invoices.Invoice
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if inv.External {
			return invoices.ErrExternalNotHere
		}
		before := inv.SenderIdentityID
		if err := inv.SetSender(identityID); err != nil {
			return err
		}
		if identityID != nil {
			if s.senders == nil {
				return senders.ErrNotFound
			}
			if err := s.senders.Usable(ctx, identityID); err != nil {
				return err
			}
		}
		out = *inv
		if sameID(before, identityID) {
			return nil
		}
		inv.UpdatedAt = s.now().UTC()
		if err := s.repo.Update(ctx, inv); err != nil {
			return err
		}
		out = *inv
		return eventrecord.Record(ctx, s.outbox, events.InvoiceUpdated, inv.ID, eventrecord.NewChanges().
			Set("sender_identity_id", before, identityID))
	})
	if err != nil {
		return nil, fmt.Errorf("setInvoiceSenderIdentity: %w", err)
	}
	return &out, nil
}

func sameID(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
