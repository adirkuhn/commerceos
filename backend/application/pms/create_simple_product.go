package pms

import (
	"context"
	"fmt"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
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
}

// CreateSimpleProductUseCase writes a simple product, its default variant
// and its SKU in one transaction (issue #223): either all exist or none,
// so a failed save can be retried without leaving a product without a
// variant or making it twice. Each step is the same as the separate
// create calls, events included.
type CreateSimpleProductUseCase struct {
	db      *gorm.DB
	product *CreateProductUseCase
	variant *CreateVariantUseCase
	sku     *CreateSKUUseCase
}

func NewCreateSimpleProductUseCase(db *gorm.DB, product *CreateProductUseCase, variant *CreateVariantUseCase, sku *CreateSKUUseCase) *CreateSimpleProductUseCase {
	return &CreateSimpleProductUseCase{db: db, product: product, variant: variant, sku: sku}
}

func (uc *CreateSimpleProductUseCase) Execute(ctx context.Context, in CreateSimpleProductInput) (*ProductDetail, error) {
	in.Product.HasVariants = false
	in.Product.SyncVariantsAsWooVariations = false
	if in.SKU != nil {
		skuIn := *in.SKU // the caller's input stays as given
		if err := prepareCreateSKUInput(&skuIn); err != nil {
			return nil, fmt.Errorf("createSimpleProduct: %w", err)
		}
		in.SKU = &skuIn
	}

	var detail ProductDetail
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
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
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("createSimpleProduct: %w", err)
	}
	return &detail, nil
}
