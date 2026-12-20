//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/locale"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// searchFixture is a small catalog of one shop, searched through the app
// role (RLS on, as in production), next to another shop's lookalike.
type searchFixture struct {
	t    *testing.T
	ctx  context.Context
	app  *gorm.DB
	repo *repositories.ProductRepo
	ids  map[string]string // product name → id
}

func newSearchFixture(t *testing.T) *searchFixture {
	t.Helper()
	db, dsn := newIntegrationDBAndDSN(t)
	_, base := newTestTenant()
	ctx := tenant.WithRole(base, tenant.RoleCustomerOwner)
	f := &searchFixture{t: t, ctx: ctx, app: newAppRoleDB(t, dsn), ids: map[string]string{}}
	f.repo = repositories.NewProductRepo(f.app)

	products := []struct {
		name, code string
		status     pmsDomain.ProductStatus
		nl         string
	}{
		{name: "Green apples", code: "GA-1"},
		{name: "Granny Smith apple", code: "GS-1"},
		{name: "Apple pie", code: "AP-1"},
		{name: "Pineapple", code: "PA-1"},
		{name: "Grape juice", code: "GJ-1"},
		{name: "Pão de queijo", code: "PQ-1", nl: "Kaasbroodje"},
		{name: "Unrelated gizmo", code: "XQ-77"},
		{name: "Ogre figurine", code: "OF-1"},
		{name: "Archived apples", code: "AA-1", status: pmsDomain.ProductStatusArchived},
	}
	seed := func(ctx context.Context, db *gorm.DB, record bool) {
		productRepo := repositories.NewProductRepo(db)
		variantRepo := repositories.NewVariantRepo(db)
		skuRepo := repositories.NewSKURepo(db)
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			tid, now := tenant.IDFromContext(ctx), time.Now()
			for _, p := range products {
				status := p.status
				if status == "" {
					status = pmsDomain.ProductStatusActive
				}
				prod := &pmsDomain.Product{TenantID: tid, Name: p.name, Slug: p.code, Status: status, CreatedAt: now, UpdatedAt: now}
				if err := productRepo.Create(ctx, prod); err != nil {
					return err
				}
				if p.nl != "" {
					if err := productRepo.SetTranslations(ctx, prod.ID, map[locale.Locale]pmsDomain.ProductTexts{locale.Dutch: {Name: p.nl}}); err != nil {
						return err
					}
				}
				v := &pmsDomain.Variant{TenantID: tid, ProductID: prod.ID, Name: "Default", CreatedAt: now, UpdatedAt: now}
				if err := variantRepo.Create(ctx, v); err != nil {
					return err
				}
				if err := skuRepo.Create(ctx, &pmsDomain.SKU{TenantID: tid, VariantID: v.ID, SKUCode: p.code,
					CurrencyCode: "EUR", Status: pmsDomain.SKUStatusActive, CreatedAt: now, UpdatedAt: now}); err != nil {
					return err
				}
				if record {
					f.ids[p.name] = prod.ID
				}
			}
			return nil
		}))
	}
	seed(ctx, db, true)
	_, other := newTestTenant()
	seed(other, db, false) // the same names in another shop: never found
	return f
}

// search lists the shop's products for query (the other filters as
// given) and returns their names in order and the count.
func (f *searchFixture) search(query string, filter pmsDomain.ProductFilter) ([]string, int64) {
	f.t.Helper()
	filter.Search = &query
	var (
		list  []pmsDomain.Product
		total int64
	)
	require.NoError(f.t, tenant.WithTenant(f.ctx, f.app, func(ctx context.Context) error {
		var err error
		list, total, err = f.repo.List(ctx, filter)
		return err
	}))
	names := make([]string, len(list))
	for i, p := range list {
		names[i] = p.Name
	}
	return names, total
}

func TestProductSearch_Integration_everyWordMatchesInAnyOrder(t *testing.T) {
	t.Parallel()
	f := newSearchFixture(t)

	for _, q := range []string{"gr app", "app gr", "APP  GR", " gr   app "} {
		names, total := f.search(q, pmsDomain.ProductFilter{})
		assert.ElementsMatch(t, []string{"Green apples", "Granny Smith apple"}, names, q)
		assert.Equal(t, int64(len(names)), total, "the count matches the list: %q", q)
	}
	names, _ := f.search("green pie", pmsDomain.ProductFilter{})
	assert.Empty(t, names, "each word must match the same product")
}

// A word of one or two characters has no trigram of its own: it matches at
// the start of a word, which the trigram indexes can serve.
func TestProductSearch_Integration_shortWordsMatchAWordStart(t *testing.T) {
	t.Parallel()
	f := newSearchFixture(t)

	names, total := f.search("gr", pmsDomain.ProductFilter{})
	assert.ElementsMatch(t, []string{"Green apples", "Granny Smith apple", "Grape juice"}, names)
	assert.Equal(t, int64(3), total)
	names, _ = f.search("gre", pmsDomain.ProductFilter{})
	assert.ElementsMatch(t, []string{"Green apples", "Ogre figurine"}, names, "three characters match anywhere")
	names, _ = f.search("ka", pmsDomain.ProductFilter{})
	assert.Equal(t, []string{"Pão de queijo"}, names, "a translated name's start")
	names, _ = f.search("xq", pmsDomain.ProductFilter{})
	assert.Equal(t, []string{"Unrelated gizmo"}, names, "a code's start")
}

func TestProductSearch_Integration_accentAndCaseInsensitive(t *testing.T) {
	t.Parallel()
	f := newSearchFixture(t)

	for _, q := range []string{"pao queijo", "QUEIJO pão", "Pão De"} {
		names, total := f.search(q, pmsDomain.ProductFilter{})
		assert.Equal(t, []string{"Pão de queijo"}, names, q)
		assert.Equal(t, int64(1), total, q)
	}
}

func TestProductSearch_Integration_toleratesTypos(t *testing.T) {
	t.Parallel()
	f := newSearchFixture(t)

	names, _ := f.search("aplpe", pmsDomain.ProductFilter{})
	assert.Contains(t, names, "Green apples", "a misspelt word still finds the product")
	names, _ = f.search("grene aplpe", pmsDomain.ProductFilter{})
	require.NotEmpty(t, names)
	assert.Equal(t, "Green apples", names[0], "misspelt words, best match first")
	names, _ = f.search("zzzznonexistentqqqq", pmsDomain.ProductFilter{})
	assert.Empty(t, names)

	// Only a word found nowhere as typed is taken for a typo: "apples" is
	// in two names, so the names merely like it ("Apple pie") stay out.
	names, total := f.search("apples", pmsDomain.ProductFilter{})
	assert.ElementsMatch(t, []string{"Green apples", "Archived apples"}, names)
	assert.Equal(t, int64(2), total)
}

func TestProductSearch_Integration_matchesTranslatedNames(t *testing.T) {
	t.Parallel()
	f := newSearchFixture(t)

	for _, q := range []string{"kaasbroodje", "broodje", "kaas pao"} {
		names, _ := f.search(q, pmsDomain.ProductFilter{})
		assert.Equal(t, []string{"Pão de queijo"}, names, q)
	}
}

func TestProductSearch_Integration_codesFirstThenBestMatches(t *testing.T) {
	t.Parallel()
	f := newSearchFixture(t)

	names, _ := f.search("xq-77", pmsDomain.ProductFilter{})
	assert.Equal(t, []string{"Unrelated gizmo"}, names)
	names, _ = f.search("gizmo XQ-77", pmsDomain.ProductFilter{})
	assert.Equal(t, []string{"Unrelated gizmo"}, names, "one word by name, one by code")

	// AP-1 is the code of Apple pie; "ap" is also in every apple's name.
	names, _ = f.search("AP-1", pmsDomain.ProductFilter{})
	require.NotEmpty(t, names)
	assert.Equal(t, "Apple pie", names[0], "the code's product first")

	// A name starting with the word, then names with a word starting
	// with it, then the word inside a word, then typos only.
	names, total := f.search("apple", pmsDomain.ProductFilter{})
	require.GreaterOrEqual(t, len(names), 5, names)
	assert.Equal(t, "Apple pie", names[0])
	assert.ElementsMatch(t, []string{"Granny Smith apple", "Green apples", "Archived apples"}, names[1:4])
	assert.Equal(t, "Pineapple", names[4])
	assert.Equal(t, int64(len(names)), total)
}

func TestProductSearch_Integration_keepsTheOtherFilters(t *testing.T) {
	t.Parallel()
	f := newSearchFixture(t)

	active := pmsDomain.ProductStatusActive
	names, total := f.search("apples", pmsDomain.ProductFilter{Status: &active})
	assert.NotContains(t, names, "Archived apples")
	assert.Equal(t, int64(len(names)), total)

	names, total = f.search("gr app", pmsDomain.ProductFilter{ExcludeIDs: []string{f.ids["Green apples"]}})
	assert.Equal(t, []string{"Granny Smith apple"}, names)
	assert.Equal(t, int64(1), total)

	include := []string{f.ids["Green apples"], f.ids["Apple pie"]}
	names, _ = f.search("app", pmsDomain.ProductFilter{AndIncludeIDs: &include})
	assert.ElementsMatch(t, []string{"Green apples", "Apple pie"}, names)

	names, total = f.search("app", pmsDomain.ProductFilter{Limit: 2})
	assert.Len(t, names, 2)
	assert.Greater(t, total, int64(2), "the count is of every match, not the page")
}

// The search reads the indexes outside row level security; it must still
// see only the shop's own products when called on its own.
func TestProductSearch_Integration_searchIDsStayInTheShop(t *testing.T) {
	t.Parallel()
	f := newSearchFixture(t)

	require.NoError(t, tenant.WithTenant(f.ctx, f.app, func(ctx context.Context) error {
		var ids []string
		require.NoError(t, tx(ctx).Raw(`SELECT public.product_search_ids('apples')`).Scan(&ids).Error)
		assert.ElementsMatch(t, []string{f.ids["Green apples"], f.ids["Archived apples"]}, ids)
		require.NoError(t, tx(ctx).Raw(`SELECT public.product_code_search_ids('XQ-77')`).Scan(&ids).Error)
		assert.Equal(t, []string{f.ids["Unrelated gizmo"]}, ids)
		return nil
	}))
	var ids []string
	require.NoError(t, f.app.Raw(`SELECT public.product_search_ids('apples')`).Scan(&ids).Error)
	assert.Empty(t, ids, "no shop set, nothing found")
}

// The search's migrations go down (functions and indexes gone, the
// previous release's search still runs) and up again.
func TestProductSearch_Integration_migrationsDownAndUp(t *testing.T) {
	t.Parallel()
	db, dsn := newIntegrationDBAndDSN(t)
	mig := newMigrator(t, dsn)
	objects := func() (functions, indexes int64) {
		require.NoError(t, db.Raw(`SELECT count(*) FROM pg_proc WHERE proname IN
			('product_search_ids', 'product_code_search_ids', 'product_translation_names')`).Scan(&functions).Error)
		require.NoError(t, db.Raw(`SELECT count(*) FROM pg_indexes WHERE indexname IN ('idx_products_slug_trgm',
			'idx_products_translation_names_trgm', 'idx_skus_sku_code_trgm', 'idx_skus_barcode_trgm', 'idx_skus_scale_code_trgm',
			'idx_barcode_aliases_code_trgm', 'idx_scale_code_aliases_code_trgm')`).Scan(&indexes).Error)
		return functions, indexes
	}
	f, i := objects()
	assert.Equal(t, []int64{3, 7}, []int64{f, i})

	mig.DownTo(20261220120000)
	f, i = objects()
	assert.Equal(t, []int64{0, 0}, []int64{f, i})
	var n int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM products WHERE immutable_unaccent(name) ILIKE immutable_unaccent('%apple%')`).Scan(&n).Error)

	mig.UpTo(20261220130700)
	f, i = objects()
	assert.Equal(t, []int64{3, 7}, []int64{f, i})
}
