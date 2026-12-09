package quotes

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// senderChecker says, in the caller's transaction, whether a sender
// identity may be picked (application/senders.Checker).
type senderChecker interface {
	Usable(ctx context.Context, id *string) error
}

// SetQuoteSenderUseCase picks the sender identity a draft quote goes out
// as; nil follows its workflow's. Making it final fixes it.
type SetQuoteSenderUseCase struct {
	db      *gorm.DB
	repo    quotes.Repository
	outbox  eventrecord.Enqueuer
	senders senderChecker
}

func NewSetQuoteSenderUseCase(db *gorm.DB, repo quotes.Repository, outbox eventrecord.Enqueuer, c senderChecker) *SetQuoteSenderUseCase {
	return &SetQuoteSenderUseCase{db: db, repo: repo, outbox: outbox, senders: c}
}

func (uc *SetQuoteSenderUseCase) Execute(ctx context.Context, id string, identityID *string) (*quotes.Quote, error) {
	if identityID != nil && *identityID == "" {
		identityID = nil
	}
	var q *quotes.Quote
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if q, err = uc.repo.FindByID(ctx, id); err != nil {
			return err
		}
		before := q.SenderIdentityID
		if err := q.SetSender(identityID); err != nil {
			return err
		}
		if identityID != nil {
			if uc.senders == nil {
				return senders.ErrNotFound
			}
			if err := uc.senders.Usable(ctx, identityID); err != nil {
				return err
			}
		}
		if sameID(before, identityID) {
			return nil
		}
		q.UpdatedAt = time.Now().UTC()
		if err := uc.repo.Update(ctx, q); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.QuoteUpdated, q.ID, eventrecord.NewChanges().
			Set("sender_identity_id", before, identityID))
	})
	if err != nil {
		return nil, fmt.Errorf("setQuoteSender: %w", err)
	}
	return q, nil
}

func sameID(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
