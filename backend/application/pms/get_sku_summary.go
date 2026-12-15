package pms

import (
	"context"
	"fmt"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// SKUSummary is what a SKU's hover card and short link need: its code,
// its product (to open), its variant and its selling price.
type SKUSummary struct {
	ID                  string
	SKUCode             string
	ProductID           string
	ProductName         string
	VariantID           string
	VariantName         string
	UnitType            pmsDomain.SKUUnitType
	PriceMinorUnits     int64
	SalePriceMinorUnits *int64
	CurrencyCode        string
}

// Narrow ports (ISP): the repositories satisfy them structurally.
type skuFinderForSummary interface {
	FindByID(ctx context.Context, id string) (*pmsDomain.SKU, error)
}
type variantFinderForSummary interface {
	FindByID(ctx context.Context, id string) (*pmsDomain.Variant, error)
}
type productFinderForSummary interface {
	FindByID(ctx context.Context, id string) (*pmsDomain.Product, error)
}

// GetSKUSummaryUseCase reads one SKU with its variant and product names.
// Read-only: no event.
type GetSKUSummaryUseCase struct {
	db       *gorm.DB
	skus     skuFinderForSummary
	variants variantFinderForSummary
	products productFinderForSummary
}

func NewGetSKUSummaryUseCase(db *gorm.DB, skus skuFinderForSummary, variants variantFinderForSummary, products productFinderForSummary) *GetSKUSummaryUseCase {
	return &GetSKUSummaryUseCase{db: db, skus: skus, variants: variants, products: products}
}

// Execute returns pmsDomain.ErrSKUNotFound for an unknown SKU.
func (uc *GetSKUSummaryUseCase) Execute(ctx context.Context, id string) (*SKUSummary, error) {
	var out SKUSummary
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		sku, err := uc.skus.FindByID(ctx, id)
		if err != nil {
			return err
		}
		variant, err := uc.variants.FindByID(ctx, sku.VariantID)
		if err != nil {
			return err
		}
		product, err := uc.products.FindByID(ctx, variant.ProductID)
		if err != nil {
			return err
		}
		out = SKUSummary{
			ID: sku.ID, SKUCode: sku.SKUCode, ProductID: product.ID, ProductName: product.Name,
			VariantID: variant.ID, VariantName: variant.Name, UnitType: sku.UnitType,
			PriceMinorUnits: sku.PriceMinorUnits, SalePriceMinorUnits: sku.SalePriceMinorUnits, CurrencyCode: sku.CurrencyCode,
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("getSKUSummary: %w", err)
	}
	return &out, nil
}
