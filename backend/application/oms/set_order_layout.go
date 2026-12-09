package oms

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// SetOrderLayoutUseCase picks the layout an order's confirmation prints
// in, at any status: it changes how the order looks on paper, nothing
// else. nil is the shop's default.
type SetOrderLayoutUseCase struct {
	db     *gorm.DB
	repo   omsDomain.SalesOrderRepository
	outbox eventrecord.Enqueuer
}

func NewSetOrderLayoutUseCase(db *gorm.DB, repo omsDomain.SalesOrderRepository, outbox eventrecord.Enqueuer) *SetOrderLayoutUseCase {
	return &SetOrderLayoutUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *SetOrderLayoutUseCase) Execute(ctx context.Context, id string, layoutID *string) error {
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, err := uc.repo.FindByID(ctx, id)
		if err != nil {
			return err
		}
		if err := uc.repo.Update(ctx, id, map[string]any{"layout_id": layoutID, "updated_at": time.Now()}); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.SalesOrderLayoutChanged, id, eventrecord.NewChanges().Set("layout_id", before.LayoutID, layoutID))
	})
	if err != nil {
		return fmt.Errorf("setOrderLayout: %w", err)
	}
	return nil
}
