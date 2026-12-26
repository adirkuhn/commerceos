//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestSKURepo_Integration_ListDisplayByIDs(t *testing.T) {
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN) // RLS applies to the app role only
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()

	productRepo := repositories.NewProductRepo(db)
	variantRepo := repositories.NewVariantRepo(db)
	mediaRepo := repositories.NewMediaRepo(db)
	skuRepo := repositories.NewSKURepo(db)

	makeSKU := func(ctx context.Context, code string, withMedia bool) (string, string, *string) {
		var skuID, productID string
		var mediaID *string
		err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			now := time.Now()
			product := &pmsDomain.Product{
				TenantID: tenant.IDFromContext(ctx), Name: "Product " + code, Slug: "product-" + code,
				Status: pmsDomain.ProductStatusActive, CreatedAt: now, UpdatedAt: now,
			}
			if err := productRepo.Create(ctx, product); err != nil {
				return err
			}
			productID = product.ID
			variant := &pmsDomain.Variant{
				TenantID: tenant.IDFromContext(ctx), ProductID: product.ID, Name: "Default", CreatedAt: now, UpdatedAt: now,
			}
			if err := variantRepo.Create(ctx, variant); err != nil {
				return err
			}
			if withMedia {
				m := &pmsDomain.Media{TenantID: tenant.IDFromContext(ctx), ProductID: &product.ID, URL: "https://img.example/" + code + ".jpg", Type: pmsDomain.MediaTypeImage, CreatedAt: now}
				if err := mediaRepo.Attach(ctx, m); err != nil {
					return err
				}
				variant.FeaturedMediaID = &m.ID
				if err := variantRepo.Update(ctx, variant); err != nil {
					return err
				}
				mediaID = &m.ID
			}
			sku := &pmsDomain.SKU{
				TenantID: tenant.IDFromContext(ctx), VariantID: variant.ID, SKUCode: code,
				PriceMinorUnits: 1000, CurrencyCode: "EUR", Status: pmsDomain.SKUStatusActive, CreatedAt: now, UpdatedAt: now,
			}
			if err := skuRepo.Create(ctx, sku); err != nil {
				return err
			}
			skuID = sku.ID
			return nil
		})
		require.NoError(t, err)
		return skuID, productID, mediaID
	}

	skuA, productA, _ := makeSKU(ctxA, "DISPLAY-A", false)
	skuC, productC, mediaC := makeSKU(ctxA, "DISPLAY-C", true)
	otherTenant, _, _ := makeSKU(ctxB, "DISPLAY-B", false)

	var found []pmsDomain.SKUDisplay
	err := tenant.WithTenant(ctxA, appDB, func(ctx context.Context) error {
		var err error
		found, err = repositories.NewSKURepo(appDB).ListDisplayByIDs(ctx, []string{skuA, skuC, otherTenant, "00000000-0000-0000-0000-000000000000"})
		return err
	})
	require.NoError(t, err)

	assert.ElementsMatch(t, []pmsDomain.SKUDisplay{
		{SKUID: skuA, SKUCode: "DISPLAY-A", ProductID: productA, ProductName: "Product DISPLAY-A"},
		{SKUID: skuC, SKUCode: "DISPLAY-C", ProductID: productC, ProductName: "Product DISPLAY-C", FeaturedMediaID: mediaC},
	}, found, "another shop's SKU and an unknown id are left out")
}
