//go:build integration

package repositories_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	apppms "github.com/adirkuhn/commerceos/application/pms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func newCreateSimpleProductUC(db *gorm.DB) *apppms.CreateSimpleProductUseCase {
	outbox := repositories.NewOutboxRepository(db)
	products, variants, skus := repositories.NewProductRepo(db), repositories.NewVariantRepo(db), repositories.NewSKURepo(db)
	return apppms.NewCreateSimpleProductUseCase(db,
		apppms.NewCreateProductUseCase(db, products, outbox),
		apppms.NewCreateVariantUseCase(db, products, variants, outbox),
		apppms.NewCreateSKUUseCase(db, variants, skus, repositories.NewSKUPriceHistoryRepo(db), outbox),
		repositories.NewProductCreateKeyRepo(db), apppms.NewGetProductUseCase(db, products, variants, skus),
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
	assert.Equal(t, 6, events(), "product, variant and SKU each raise pms.product.changed and their own created event, as the separate calls do")
}

// QA5 (#232): the same save sent again with its Idempotency-Key, also at
// the same moment, makes one product and gets that product back each
// time. Another tenant's same key is its own; a deleted product's key is
// free again.
func TestCreateSimpleProduct_Integration_IdempotencyKey(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	uc := newCreateSimpleProductUC(db)
	in := apppms.CreateSimpleProductInput{
		Product: apppms.CreateProductInput{Name: "Wool blanket", Status: pmsDomain.ProductStatusDraft},
		SKU: &apppms.CreateSKUInput{SKUCode: "BLANKET-1", PriceMinorUnits: 4500, CurrencyCode: "EUR",
			Status: pmsDomain.SKUStatusActive},
		IdempotencyKey: "form-session-1",
	}

	const n = 4
	got := make(chan *apppms.ProductDetail, n)
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := uc.Execute(ctx, in)
			errs <- err
			got <- d
		}()
	}
	wg.Wait()
	close(errs)
	close(got)
	for err := range errs {
		require.NoError(t, err)
	}
	var id string
	for d := range got {
		if id == "" {
			id = d.Product.ID
		}
		assert.Equal(t, id, d.Product.ID, "every repeat gets the first product")
		require.Len(t, d.Variants, 1)
		require.Len(t, d.Variants[0].SKUs, 1)
		assert.Equal(t, "BLANKET-1", d.Variants[0].SKUs[0].SKUCode)
	}
	assert.Equal(t, 1, countRows(t, db, ctx, `SELECT count(*) FROM products WHERE name = 'Wool blanket'`))
	assert.Equal(t, 1, countRows(t, db, ctx, `SELECT count(*) FROM pms_product_create_keys WHERE product_id = ?`, id))

	// Another tenant's same key is its own. (This connection bypasses
	// RLS, so its product needs its own slug and SKU code.)
	_, other := newTestTenant()
	otherIn := in
	otherIn.Product.Name = "Wool blanket XL"
	otherSKU := *in.SKU
	otherSKU.SKUCode = "BLANKET-2"
	otherIn.SKU = &otherSKU
	d, err := uc.Execute(other, otherIn)
	require.NoError(t, err)
	assert.NotEqual(t, id, d.Product.ID)

	// Deleting the product frees its key.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewProductRepo(db).Delete(ctx, id)
	}))
	assert.Zero(t, countRows(t, db, ctx, `SELECT count(*) FROM pms_product_create_keys WHERE product_id = ?`, id))
}
