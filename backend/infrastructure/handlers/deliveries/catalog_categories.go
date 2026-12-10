package deliveries

import (
	"context"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// catalogCategories reads product categories from the catalog for the
// delivery list (application/deliveries' productCategorySource).
type catalogCategories struct {
	db         *gorm.DB
	products   *repositories.ProductRepo
	categories *repositories.CategoryRepo
}

func newCatalogCategories(db *gorm.DB) *catalogCategories {
	return &catalogCategories{db: db, products: repositories.NewProductRepo(db), categories: repositories.NewCategoryRepo(db)}
}

func (c *catalogCategories) ProductCategories(ctx context.Context, productIDs []string) (map[string]string, error) {
	var out map[string]string
	err := tenant.WithTenant(ctx, c.db, func(ctx context.Context) error {
		var err error
		out, err = c.products.CategoryIDs(ctx, productIDs)
		return err
	})
	return out, err
}

func (c *catalogCategories) CategoryParents(ctx context.Context) (map[string]string, error) {
	parents := map[string]string{}
	err := tenant.WithTenant(ctx, c.db, func(ctx context.Context) error {
		all, err := c.categories.List(ctx)
		if err != nil {
			return err
		}
		for _, cat := range all {
			if cat.ParentID != nil {
				parents[cat.ID] = *cat.ParentID
			}
		}
		return nil
	})
	return parents, err
}
