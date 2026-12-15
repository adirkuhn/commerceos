package inventory

import (
	"context"
	"fmt"

	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// batchMovementLister is the one movement lookup GetBatchUseCase needs
// (ISP); batchFinder is shared with the acknowledgement use cases.
type batchMovementLister interface {
	ListByBatch(ctx context.Context, batchID string) ([]invDomain.StockMovement, error)
}

// GetBatchUseCase reads one lot with what is left of it (summed from its
// movements, as ListBatchesUseCase does), for its hover card. Read-only:
// no event.
type GetBatchUseCase struct {
	db        *gorm.DB
	batches   batchFinder
	movements batchMovementLister
}

func NewGetBatchUseCase(db *gorm.DB, batches batchFinder, movements batchMovementLister) *GetBatchUseCase {
	return &GetBatchUseCase{db: db, batches: batches, movements: movements}
}

// Execute returns invDomain.ErrBatchNotFound for an unknown batch.
func (uc *GetBatchUseCase) Execute(ctx context.Context, id string) (*invDomain.Batch, error) {
	var out *invDomain.Batch
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		batch, err := uc.batches.FindByID(ctx, id)
		if err != nil {
			return err
		}
		movements, err := uc.movements.ListByBatch(ctx, batch.ID)
		if err != nil {
			return err
		}
		batch.Quantity = 0
		for _, m := range movements {
			batch.Quantity += m.QuantityDelta
		}
		out = batch
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("getBatch: %w", err)
	}
	return out, nil
}
