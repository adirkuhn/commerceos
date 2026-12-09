package oms

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/senders"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// senderChecker says, in the caller's transaction, whether a sender
// identity may be picked (application/senders.Checker).
type senderChecker interface {
	Usable(ctx context.Context, id *string) error
}

// SetOrderSenderUseCase picks the sender identity an order's
// confirmation goes out as, at any status; nil follows its workflow's.
type SetOrderSenderUseCase struct {
	db      *gorm.DB
	repo    omsDomain.SalesOrderRepository
	outbox  eventrecord.Enqueuer
	senders senderChecker
}

func NewSetOrderSenderUseCase(db *gorm.DB, repo omsDomain.SalesOrderRepository, outbox eventrecord.Enqueuer, c senderChecker) *SetOrderSenderUseCase {
	return &SetOrderSenderUseCase{db: db, repo: repo, outbox: outbox, senders: c}
}

func (uc *SetOrderSenderUseCase) Execute(ctx context.Context, id string, identityID *string) error {
	if identityID != nil && *identityID == "" {
		identityID = nil
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, err := uc.repo.FindByID(ctx, id)
		if err != nil {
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
		if sameSender(before.SenderIdentityID, identityID) {
			return nil
		}
		if err := uc.repo.Update(ctx, id, map[string]any{"sender_identity_id": identityID, "updated_at": time.Now()}); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.SalesOrderSenderChanged, id,
			eventrecord.NewChanges().Set("sender_identity_id", before.SenderIdentityID, identityID))
	})
	if err != nil {
		return fmt.Errorf("setOrderSender: %w", err)
	}
	return nil
}

func sameSender(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
