//go:build integration

package repositories_test

import (
	"context"
	"strings"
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

// seedDedupeProduct stores a product with one SKU; created orders the
// products by age.
func seedDedupeProduct(t *testing.T, db *gorm.DB, ctx context.Context, name, code, barcode string, created time.Time) (productID, skuID string) {
	t.Helper()
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tid := tenant.IDFromContext(ctx)
		p := &pmsDomain.Product{TenantID: tid, Name: name, Slug: strings.ToLower(code) + "-" + created.Format("150405"),
			Status: pmsDomain.ProductStatusActive, CreatedAt: created, UpdatedAt: created}
		require.NoError(t, repositories.NewProductRepo(db).Create(ctx, p))
		v := &pmsDomain.Variant{TenantID: tid, ProductID: p.ID, Name: "Default", CreatedAt: created, UpdatedAt: created}
		require.NoError(t, repositories.NewVariantRepo(db).Create(ctx, v))
		s := &pmsDomain.SKU{TenantID: tid, VariantID: v.ID, SKUCode: code, Barcode: barcode, CurrencyCode: "EUR",
			Status: pmsDomain.SKUStatusActive, CreatedAt: created, UpdatedAt: created}
		require.NoError(t, repositories.NewSKURepo(db).Create(ctx, s))
		productID, skuID = p.ID, s.ID
		return nil
	}))
	return productID, skuID
}

func listProduct(t *testing.T, db *gorm.DB, ctx context.Context, productID, connectionID, externalID string) {
	t.Helper()
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return tx(ctx).Exec(`INSERT INTO product_channel_listings (tenant_id, product_id, connection_id, provider, external_id)
			VALUES (?, ?, ?, 'woocommerce', ?)`, tenant.IDFromContext(ctx), productID, connectionID, externalID).Error
	}))
}

// A product typed in by hand and the same product imported from the web
// shop (its SKU code written another way, the same EAN): listed as one
// stored twice; the merge moves the shop's listing to the product kept.
// Two products both listed on the shop are never merged.
func TestProductDedupe_Integration_ListAndMerge(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	day := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	shop := seedWooConnection(t, db, ctx, "https://shop.example")
	keepID, keepSKU := seedDedupeProduct(t, db, ctx, "Wildflower honey 500 g", "HONEY-500", "", day)
	dropID, dropSKU := seedDedupeProduct(t, db, ctx, "Honey jar", "honey500", "8710001000016", day.Add(time.Hour))
	otherID, _ := seedDedupeProduct(t, db, ctx, "Clover honey", "CLOVER-1", "08710001000016", day.Add(2*time.Hour))
	seedDedupeProduct(t, db, ctx, "Beeswax candle", "CANDLE-1", "8710001000018", day.Add(3*time.Hour)) // invalid check digit
	listProduct(t, db, ctx, dropID, shop, "501")
	listProduct(t, db, ctx, otherID, shop, "502")

	skuRepo := repositories.NewSKURepo(db)
	pairs, err := apppms.NewListProductDuplicatesUseCase(db, skuRepo).Execute(ctx)
	require.NoError(t, err)
	require.Len(t, pairs, 2)
	byDrop := map[string]apppms.ProductDuplicatePair{}
	for _, p := range pairs {
		byDrop[p.Drop.ID] = p
	}
	assert.Equal(t, keepID, byDrop[dropID].Keep.ID)
	assert.Equal(t, []string{pmsDomain.ReasonSameSKU}, byDrop[dropID].Reasons)
	assert.Equal(t, dropID, byDrop[otherID].Keep.ID, "the same EAN, one written with a leading zero")
	assert.Equal(t, []string{pmsDomain.ReasonSameBarcode}, byDrop[otherID].Reasons)

	// An import's lookup is an index scan.
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		got, err := skuRepo.SKUsByKeys(ctx, []string{pmsDomain.SKUKey("Honey 500")}, []string{pmsDomain.GTINKey("8710001000016")})
		require.NoError(t, err)
		assert.Len(t, got, 3)
		return nil
	}))

	owner := tenant.WithRole(ctx, tenant.RoleCustomerOwner)
	_, err = newMergeUseCase(db).Execute(owner, apppms.MergeProductsInput{SourceProductID: otherID, TargetProductID: dropID, MergedBy: "user-1"})
	assert.ErrorIs(t, err, pmsDomain.ErrMergeChannelConflict, "both are listed on the shop")

	_, err = newMergeUseCase(db).Execute(owner, apppms.MergeProductsInput{SourceProductID: dropID, TargetProductID: keepID, MergedBy: "user-1",
		Pairs: []pmsDomain.SKUMergePair{{SourceSKUID: dropSKU, TargetSKUID: keepSKU}}})
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var listed string
		require.NoError(t, tx(ctx).Raw(`SELECT product_id FROM product_channel_listings WHERE connection_id = ? AND external_id = '501'`, shop).Scan(&listed).Error)
		assert.Equal(t, keepID, listed, "the shop's product now syncs with the product kept")
		return nil
	}))
}

func TestProductDedupe_Integration_LookupsUseTheIndexes(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	seedDedupeProduct(t, db, ctx, "Seed", "SEED-1", "", time.Now())
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error, q) }
		exec(`INSERT INTO products (tenant_id, name, slug, status) SELECT ?, 'Product ' || g, 'product-' || g, 'active' FROM generate_series(1, ?) g`, tid, volume(20000, 500))
		exec(`INSERT INTO variants (tenant_id, product_id, name) SELECT tenant_id, id, 'Default' FROM products WHERE slug LIKE 'product-%'`)
		exec(`INSERT INTO skus (tenant_id, variant_id, sku_code, barcode, currency_code, status)
			SELECT v.tenant_id, v.id, 'P-' || substr(p.slug, 9), lpad(substr(p.slug, 9), 13, '0'), 'EUR', 'active'
			FROM variants v JOIN products p ON p.id = v.product_id WHERE p.slug LIKE 'product-%'`)
		exec(`ANALYZE skus`)
		exec(`SET LOCAL enable_seqscan = off`)
		for _, q := range []struct{ sql, index string }{
			{`EXPLAIN SELECT id FROM skus WHERE tenant_id = '` + tid + `' AND party_key(sku_code) IN ('P100', 'P200')`, "skus_code_key_idx"},
			{`EXPLAIN SELECT id FROM skus WHERE tenant_id = '` + tid + `' AND barcode <> '' AND gtin_key(barcode) IN ('00000000000100')`, "skus_gtin_key_idx"},
		} {
			var plan []string
			require.NoError(t, tx(ctx).Raw(q.sql).Scan(&plan).Error)
			assert.Contains(t, strings.Join(plan, "\n"), q.index, q.sql)
		}
		return nil
	}))
	start := time.Now()
	pairs, err := apppms.NewListProductDuplicatesUseCase(db, repositories.NewSKURepo(db)).Execute(ctx)
	require.NoError(t, err)
	assert.Empty(t, pairs)
	assertNotSlow(t, time.Since(start), 3*time.Second, "the list on %d products", volume(20000, 500))
}
