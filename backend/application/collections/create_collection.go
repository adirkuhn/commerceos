package collections

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/collections"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type CreateCollectionUseCase struct{ deps Deps }

func NewCreateCollectionUseCase(deps Deps) *CreateCollectionUseCase {
	return &CreateCollectionUseCase{deps: deps}
}

// Execute creates a collection; a manual one with productIDs, in that
// order, in the same transaction (#231: one call, one rule). productIDs
// on a smart collection is refused (ErrNotManual).
func (uc *CreateCollectionUseCase) Execute(ctx context.Context, d collections.Draft, productIDs []string) (*collections.Collection, error) {
	if len(productIDs) > 0 {
		if err := collections.ValidateManualProducts(productIDs); err != nil {
			return nil, fmt.Errorf("createCollection: %w", err)
		}
	}
	var out collections.Collection
	err := tenant.WithTenant(ctx, uc.deps.DB, func(ctx context.Context) error {
		c, err := collections.New(tenant.IDFromContext(ctx), d, uc.deps.Now())
		if err != nil {
			return err
		}
		if len(productIDs) > 0 && c.Type != collections.TypeManual {
			return collections.ErrNotManual
		}
		if err := uc.deps.Repo.Create(ctx, &c); err != nil {
			return err
		}
		if len(productIDs) > 0 {
			if err := uc.deps.Repo.SetManualProducts(ctx, c.ID, productIDs); err != nil {
				return err
			}
		}
		out = c
		return uc.deps.changed(ctx, c, false)
	})
	if err != nil {
		return nil, fmt.Errorf("createCollection: %w", err)
	}
	return &out, nil
}
