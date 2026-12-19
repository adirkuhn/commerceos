package pms

import (
	"context"
	"fmt"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/domain/sendstate"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// CreateSimpleProductInput is a product without variants as the admin's
// new-product form makes it: the product, its one default variant and,
// when a SKU code was given, that variant's SKU.
type CreateSimpleProductInput struct {
	// Product's HasVariants and SyncVariantsAsWooVariations are ignored: a
	// simple product has neither.
	Product CreateProductInput
	// VariantName names the default variant; empty takes the product's
	// name.
	VariantName string
	// SKU is nil for a product without a SKU yet. Its VariantID is ignored.
	SKU *CreateSKUInput
	// IdempotencyKey is one save of the form (its Idempotency-Key): sent
	// again, the product it made is returned and nothing is made. Empty
	// makes a product each time.
	IdempotencyKey string
}

// productGetter reads a product with its variants and SKUs
// (GetProductUseCase).
type productGetter interface {
	Execute(ctx context.Context, id string) (*ProductDetail, error)
}

// CreateSimpleProductUseCase writes a simple product, its default variant
// and its SKU in one transaction (issue #223): either all exist or none,
// so a failed save can be retried without leaving a product without a
// variant. Each step is the same as the separate create calls, events
// included. A save sent again with its idempotency key, after its answer
// was lost, gets the product the first one made (issue #232).
type CreateSimpleProductUseCase struct {
	db      *gorm.DB
	product *CreateProductUseCase
	variant *CreateVariantUseCase
	sku     *CreateSKUUseCase
	keys    pmsDomain.ProductCreateKeyRepository
	get     productGetter
}

func NewCreateSimpleProductUseCase(db *gorm.DB, product *CreateProductUseCase, variant *CreateVariantUseCase, sku *CreateSKUUseCase,
	keys pmsDomain.ProductCreateKeyRepository, get productGetter) *CreateSimpleProductUseCase {
	return &CreateSimpleProductUseCase{db: db, product: product, variant: variant, sku: sku, keys: keys, get: get}
}

func (uc *CreateSimpleProductUseCase) Execute(ctx context.Context, in CreateSimpleProductInput) (*ProductDetail, error) {
	key, ok := sendstate.CleanKey(in.IdempotencyKey)
	if !ok {
		return nil, fmt.Errorf("createSimpleProduct: %w", pmsDomain.ErrProductCreateKey)
	}
	in.Product.HasVariants = false
	in.Product.SyncVariantsAsWooVariations = false
	if in.SKU != nil {
		skuIn := *in.SKU // the caller's input stays as given
		if err := prepareCreateSKUInput(&skuIn); err != nil {
			return nil, fmt.Errorf("createSimpleProduct: %w", err)
		}
		in.SKU = &skuIn
	}

	var (
		detail ProductDetail
		// made is the product an earlier save with the same key made.
		made string
	)
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if key != "" {
			var err error
			if made, err = uc.keys.ProductForCreateKey(ctx, key); err != nil || made != "" {
				return err
			}
		}
		product, err := uc.product.create(ctx, in.Product)
		if err != nil {
			return err
		}
		name := in.VariantName
		if name == "" {
			name = product.Name
		}
		variant, err := uc.variant.create(ctx, CreateVariantInput{ProductID: product.ID, Name: name})
		if err != nil {
			return err
		}
		skus := []pmsDomain.SKU{}
		if in.SKU != nil {
			skuIn := *in.SKU
			skuIn.VariantID = variant.ID
			sku, err := uc.sku.create(ctx, skuIn)
			if err != nil {
				return err
			}
			skus = append(skus, *sku)
		}
		detail = ProductDetail{Product: *product, Variants: []VariantDetail{{Variant: *variant, SKUs: skus}}}
		if key != "" {
			return uc.keys.RememberCreateKey(ctx, key, product.ID)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("createSimpleProduct: %w", err)
	}
	if made != "" {
		first, err := uc.get.Execute(ctx, made)
		if err != nil {
			return nil, fmt.Errorf("createSimpleProduct: %w", err)
		}
		return first, nil
	}
	return &detail, nil
}
