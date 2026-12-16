package collections

import (
	"context"
	"fmt"
	"slices"

	"gorm.io/gorm"

	apppms "github.com/adirkuhn/commerceos/application/pms"
	"github.com/adirkuhn/commerceos/domain/collections"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// productCollectionsPageSize is how many collections one List call reads
// while looking for the ones holding a product.
const productCollectionsPageSize = 100

// productCollectionsProducts reads one product through its own module's
// use case (PMS get-product), never the PMS repository. That use case opens
// its own tenant transaction, so it runs before, not inside, the collections
// one.
type productCollectionsProducts interface {
	Execute(ctx context.Context, id string) (*apppms.ProductDetail, error)
}

// productCollectionsMembership is the collection reads that answer "is
// this product in it": the hand-picked list of a manual collection and
// the rule evaluation of a smart one (the storefront's own matcher).
type productCollectionsMembership interface {
	List(ctx context.Context, publishedOnly bool, limit, offset int) ([]collections.Collection, int64, error)
	ManualProducts(ctx context.Context, collectionID string) ([]string, error)
	ResolveProductIDs(ctx context.Context, c collections.Collection, limit int) ([]string, error)
}

// ListProductCollectionsUseCase lists the collections a product is in,
// visible or not, by name: manual ones that hand-picked it and smart ones
// whose rules it matches.
//
// Cost: one query per collection (its hand-picked list, or its rules
// evaluated by ResolveProductIDs, the same query the storefront runs).
// Shops have few collections, so this is fine for a product page; a smart
// collection counts a product only within its first MaxResolvedProducts,
// as the storefront does, and like the storefront only active products
// match rules.
type ListProductCollectionsUseCase struct {
	db          *gorm.DB
	products    productCollectionsProducts
	collections productCollectionsMembership
}

func NewListProductCollectionsUseCase(db *gorm.DB, products productCollectionsProducts, membership productCollectionsMembership) *ListProductCollectionsUseCase {
	return &ListProductCollectionsUseCase{db: db, products: products, collections: membership}
}

func (uc *ListProductCollectionsUseCase) Execute(ctx context.Context, productID string) ([]collections.Collection, error) {
	if _, err := uc.products.Execute(ctx, productID); err != nil {
		return nil, fmt.Errorf("listProductCollections: %w", err)
	}
	out := []collections.Collection{}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		for offset := 0; ; offset += productCollectionsPageSize {
			page, total, err := uc.collections.List(ctx, false, productCollectionsPageSize, offset)
			if err != nil {
				return err
			}
			for _, c := range page {
				in, err := uc.contains(ctx, c, productID)
				if err != nil {
					return err
				}
				if in {
					out = append(out, c)
				}
			}
			if len(page) == 0 || int64(offset+len(page)) >= total {
				return nil
			}
		}
	})
	if err != nil {
		return nil, fmt.Errorf("listProductCollections: %w", err)
	}
	return out, nil
}

func (uc *ListProductCollectionsUseCase) contains(ctx context.Context, c collections.Collection, productID string) (bool, error) {
	var ids []string
	var err error
	if c.Type == collections.TypeManual {
		ids, err = uc.collections.ManualProducts(ctx, c.ID)
	} else {
		ids, err = uc.collections.ResolveProductIDs(ctx, c, MaxResolvedProducts)
	}
	if err != nil {
		return false, fmt.Errorf("collection %s: %w", c.ID, err)
	}
	return slices.Contains(ids, productID), nil
}
