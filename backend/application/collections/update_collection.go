package collections

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/collections"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type UpdateCollectionUseCase struct{ deps Deps }

func NewUpdateCollectionUseCase(deps Deps) *UpdateCollectionUseCase {
	return &UpdateCollectionUseCase{deps: deps}
}

// Execute replaces the collection's settings. Turning a manual collection
// smart drops its hand-picked products (they'd never be read again).
//
// productIDs, when not nil, replaces a manual collection's products, in
// that order, in the same transaction as the settings (#243: one call, one
// rule, never half-saved). nil leaves the products as they are; products
// on a smart collection are refused (ErrNotManual). It records the same
// changes as saving the settings and then the products did: one
// collections.collection.changed for each.
func (uc *UpdateCollectionUseCase) Execute(ctx context.Context, id string, d collections.Draft, productIDs []string) (*collections.Collection, error) {
	if productIDs != nil {
		if err := collections.ValidateManualProducts(productIDs); err != nil {
			return nil, fmt.Errorf("updateCollection: %w", err)
		}
	}
	var out collections.Collection
	err := tenant.WithTenant(ctx, uc.deps.DB, func(ctx context.Context) error {
		c, err := uc.deps.Repo.FindByID(ctx, id)
		if err != nil {
			return err
		}
		wasManual := c.Type == collections.TypeManual
		if err := c.Update(d, uc.deps.Now()); err != nil {
			return err
		}
		if len(productIDs) > 0 && c.Type != collections.TypeManual {
			return collections.ErrNotManual
		}
		if err := uc.deps.Repo.Update(ctx, c); err != nil {
			return err
		}
		if wasManual && c.Type != collections.TypeManual {
			if err := uc.deps.Repo.SetManualProducts(ctx, c.ID, nil); err != nil {
				return err
			}
		}
		if err := uc.deps.changed(ctx, *c, false); err != nil {
			return err
		}
		out = *c
		if productIDs == nil || c.Type != collections.TypeManual {
			return nil
		}
		if err := uc.deps.Repo.SetManualProducts(ctx, c.ID, productIDs); err != nil {
			return err
		}
		return uc.deps.changed(ctx, *c, false)
	})
	if err != nil {
		return nil, fmt.Errorf("updateCollection: %w", err)
	}
	return &out, nil
}
