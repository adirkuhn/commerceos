//go:build integration

package repositories_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	apppms "github.com/adirkuhn/commerceos/application/pms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

func newCreateSimpleProductUC(db *gorm.DB) *apppms.CreateSimpleProductUseCase {
	outbox := repositories.NewOutboxRepository(db)
	products, variants, skus := repositories.NewProductRepo(db), repositories.NewVariantRepo(db), repositories.NewSKURepo(db)
	return apppms.NewCreateSimpleProductUseCase(db,
		apppms.NewCreateProductUseCase(db, products, outbox),
		apppms.NewCreateVariantUseCase(db, products, variants, outbox),
		apppms.NewCreateSKUUseCase(db, variants, skus, repositories.NewSKUPriceHistoryRepo(db), outbox),
	)
}

// A simple product's product, variant and SKU are written together: a
// SKU code already in use leaves no product and no event behind, so the
// same save sent again with another code makes exactly one product.
func TestCreateSimpleProduct_Integration_AllOrNothing(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	seedDedupeProduct(t, db, ctx, "Existing towel", "TOWEL-1", "", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	uc := newCreateSimpleProductUC(db)
	events := func() int {
		var n int
		require.NoError(t, db.Raw(`SELECT count(*) FROM outbox_messages WHERE payload->>'tenant_id' = ?`, tenantID).Scan(&n).Error)
		return n
	}
	named := func(name string) int {
		return countRows(t, db, ctx, `SELECT count(*) FROM products WHERE name = ?`, name)
	}
	in := apppms.CreateSimpleProductInput{
		Product: apppms.CreateProductInput{Name: "Linen towel", Status: pmsDomain.ProductStatusDraft},
		SKU: &apppms.CreateSKUInput{SKUCode: "TOWEL-1", PriceMinorUnits: 1250, CurrencyCode: "EUR",
			Status: pmsDomain.SKUStatusActive},
	}

	_, err := uc.Execute(ctx, in)
	require.ErrorIs(t, err, pmsDomain.ErrDuplicateSKUCode)
	assert.Zero(t, named("Linen towel"), "no product without a variant is left behind")
	assert.Zero(t, countRows(t, db, ctx, `SELECT count(*) FROM variants v JOIN products p ON p.id = v.product_id WHERE p.name = 'Linen towel'`))
	assert.Zero(t, events(), "a rolled-back save raises no event")

	in.SKU.SKUCode = "TOWEL-2"
	detail, err := uc.Execute(ctx, in)
	require.NoError(t, err)
	assert.Equal(t, 1, named("Linen towel"))
	require.Len(t, detail.Variants, 1)
	require.Len(t, detail.Variants[0].SKUs, 1)
	assert.Equal(t, 1, countRows(t, db, ctx, `SELECT count(*) FROM skus s JOIN variants v ON v.id = s.variant_id
		WHERE v.product_id = ? AND s.sku_code = 'TOWEL-2'`, detail.Product.ID))
	assert.Equal(t, 1, countRows(t, db, ctx, `SELECT count(*) FROM sku_price_history WHERE sku_id = ?`, detail.Variants[0].SKUs[0].ID))
	assert.Equal(t, 3, events(), "product, variant and SKU each raise pms.product.changed, as the separate calls do")
}
