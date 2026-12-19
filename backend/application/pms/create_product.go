package pms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/outbox"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

type CreateProductInput struct {
	Name                        string
	Description                 string
	CategoryID                  *string
	Status                      pmsDomain.ProductStatus
	HasVariants                 bool
	SyncVariantsAsWooVariations bool
	Tags                        []string
}

type CreateProductUseCase struct {
	db          *gorm.DB
	productRepo pmsDomain.ProductRepository
	outboxRepo  outbox.Repository
}

func NewCreateProductUseCase(db *gorm.DB, productRepo pmsDomain.ProductRepository, outboxRepo outbox.Repository) *CreateProductUseCase {
	return &CreateProductUseCase{db: db, productRepo: productRepo, outboxRepo: outboxRepo}
}

func (uc *CreateProductUseCase) Execute(ctx context.Context, in CreateProductInput) (*pmsDomain.Product, error) {
	var product *pmsDomain.Product
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		product, err = uc.create(ctx, in)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("createProduct: %w", err)
	}
	return product, nil
}

// create writes the product and its pms.product.changed and
// pms.product.created events inside the
// caller's tenant.WithTenant transaction (see CreateSimpleProductUseCase).
func (uc *CreateProductUseCase) create(ctx context.Context, in CreateProductInput) (*pmsDomain.Product, error) {
	slug := Slugify(in.Name)
	_, err := uc.productRepo.FindBySlug(ctx, slug)
	if err == nil {
		return nil, pmsDomain.ErrDuplicateSlug
	}
	if !errors.Is(err, pmsDomain.ErrProductNotFound) {
		return nil, err
	}

	now := time.Now()
	product := pmsDomain.Product{
		TenantID:                    tenant.IDFromContext(ctx),
		CategoryID:                  in.CategoryID,
		Name:                        in.Name,
		Slug:                        slug,
		Description:                 in.Description,
		Status:                      in.Status,
		HasVariants:                 in.HasVariants,
		SyncVariantsAsWooVariations: in.SyncVariantsAsWooVariations,
		Tags:                        in.Tags,
		CreatedAt:                   now,
		UpdatedAt:                   now,
	}
	if err := uc.productRepo.Create(ctx, &product); err != nil {
		return nil, err
	}
	if err := enqueueProductChanged(ctx, uc.outboxRepo, product.ID); err != nil {
		return nil, err
	}
	if err := eventrecord.Record(ctx, uc.outboxRepo, events.ProductCreated, product.ID, eventrecord.Data{
		"name": product.Name, "slug": product.Slug, "status": product.Status, "category_id": product.CategoryID, "has_variants": product.HasVariants,
	}); err != nil {
		return nil, err
	}
	return &product, nil
}
