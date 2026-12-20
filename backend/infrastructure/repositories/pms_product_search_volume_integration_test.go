//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// seedSearchCatalog puts n products of a shop straight into the tables:
// names made of an adjective, a noun (some accented) and a number, one
// variant each with 1 to 3 SKUs (code SKU-000001…, barcode 87…, every
// seventh a scale code), a barcode alias on every tenth SKU, a scale code
// alias on every thirteenth, and a Dutch name on every fifth product.
func seedSearchCatalog(t *testing.T, db *gorm.DB, tid string, n int) {
	t.Helper()
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec(`SET LOCAL session_replication_role = replica`).Error)
		require.NoError(t, tx.Exec(`INSERT INTO products (tenant_id, name, slug, status, translations, created_at, updated_at)
			SELECT ?,
				(ARRAY['Green', 'Red', 'Golden', 'Fresh', 'Organic', 'Smoked', 'Sweet', 'Crispy', 'Wild', 'Café'])[1 + g % 10] || ' ' ||
				(ARRAY['apples', 'pears', 'Feijão', 'bread', 'cheese', 'Açaí', 'widgets', 'tomatoes', 'olives', 'coffee',
					'pão', 'queijo', 'granola', 'grapes', 'apricots'])[1 + (g / 10) % 15] || ' ' || g,
				'vol-' || g, 'active',
				CASE WHEN g % 5 = 0 THEN jsonb_build_object('nl', jsonb_build_object('name', 'Vertaald artikel ' || g)) ELSE '{}' END,
				now() - g * interval '1 minute', now()
			FROM generate_series(1, ?) g`, tid, n).Error)
		require.NoError(t, tx.Exec(`INSERT INTO variants (tenant_id, product_id, name)
			SELECT tenant_id, id, 'Default' FROM products WHERE tenant_id = ?`, tid).Error)
		require.NoError(t, tx.Exec(`INSERT INTO skus (tenant_id, variant_id, sku_code, barcode, scale_code, currency_code)
			SELECT tenant_id, id, 'SKU-' || lpad(n::text, 6, '0'), '87' || lpad(n::text, 11, '0'),
				CASE WHEN n % 7 = 0 THEN '2' || lpad(n::text, 6, '0') END, 'EUR'
			FROM (SELECT v.tenant_id, v.id, row_number() OVER () AS n
				FROM variants v CROSS JOIN LATERAL generate_series(1, 1 + abs(hashtext(v.id::text)) % 3) k
				WHERE v.tenant_id = ?) s`, tid).Error)
		require.NoError(t, tx.Exec(`INSERT INTO barcode_aliases (tenant_id, sku_id, code)
			SELECT tenant_id, id, '99' || substr(barcode, 3) FROM skus WHERE tenant_id = ? AND substr(sku_code, 5)::int % 10 = 0`, tid).Error)
		return tx.Exec(`INSERT INTO scale_code_aliases (tenant_id, sku_id, code)
			SELECT tenant_id, id, '3' || substr(sku_code, 6) FROM skus WHERE tenant_id = ? AND substr(sku_code, 5)::int % 13 = 0`, tid).Error
	}))
	for _, table := range []string{"products", "variants", "skus", "barcode_aliases", "scale_code_aliases"} {
		require.NoError(t, db.Exec(`ANALYZE `+table).Error)
	}
}

// explainAnalyze runs fn in a tenant transaction and logs the plan, run
// for real (EXPLAIN ANALYZE, BUFFERS), of each distinct query it read with.
// It only logs: what is guarded is the plan (queryPlans) and the clock.
func explainAnalyze(t *testing.T, ctx context.Context, db *gorm.DB, name string, fn func(ctx context.Context) error) {
	t.Helper()
	var (
		mu   sync.Mutex
		seen = map[string]bool{}
		sqls []string
	)
	record := func(tx *gorm.DB) {
		q := tx.Dialector.Explain(tx.Statement.SQL.String(), tx.Statement.Vars...)
		head := strings.ToUpper(strings.TrimSpace(q))
		if !strings.HasPrefix(head, "SELECT") && !strings.HasPrefix(head, "WITH") {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if !seen[q] {
			seen[q] = true
			sqls = append(sqls, q)
		}
	}
	const cb = "test:record_analyze"
	require.NoError(t, db.Callback().Query().After("gorm:query").Register(cb, record))
	require.NoError(t, db.Callback().Row().After("gorm:row").Register(cb, record))
	err := tenant.WithTenant(ctx, db, fn)
	require.NoError(t, db.Callback().Query().Remove(cb))
	require.NoError(t, db.Callback().Row().Remove(cb))
	require.NoError(t, err)

	execTime := regexp.MustCompile(`Execution Time: ([0-9.]+) ms`)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		for _, q := range sqls {
			var lines []string
			if err := tx(ctx).Raw("EXPLAIN (ANALYZE, BUFFERS) " + q).Scan(&lines).Error; err != nil {
				return err
			}
			plan := strings.Join(lines, "\n")
			kind := "list"
			if strings.Contains(q, "count(*)") {
				kind = "count"
			}
			took := "?"
			if m := execTime.FindStringSubmatch(plan); m != nil {
				took = m[1] + " ms"
			}
			t.Logf("EXPLAIN %s %s: %s\n%s\n%s", name, kind, took, q, plan)
		}
		return nil
	}))
}

// A shop with 20k products: the product search (the phone app's and the
// admin's) stays quick for a word, a prefix, a typo, a code, a barcode and
// several words, and reads products, SKUs and aliases through indexes.
func TestProductSearch_Integration_volume(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("volume")
	}
	gdb, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	tid, base := newTestTenant()
	ctx := tenant.WithRole(base, tenant.RoleCustomerOwner)
	n := volume(20_000, 600)
	seedSearchCatalog(t, gdb, tid, n)
	otherID, _ := newTestTenant()
	seedSearchCatalog(t, gdb, otherID, volume(5_000, 100))

	repo := repositories.NewProductRepo(app)
	code := fmt.Sprintf("SKU-%06d", 500)
	barcode := fmt.Sprintf("87%011d", 500)
	var codeOwner string
	require.NoError(t, gdb.Raw(`SELECT v.product_id FROM skus s JOIN variants v ON v.id = s.variant_id
		WHERE s.tenant_id = ? AND s.sku_code = ?`, tid, code).Scan(&codeOwner).Error)

	for _, tc := range []struct {
		name, search string
		usual        time.Duration
		check        func(t *testing.T, list []pmsDomain.Product, total int64)
	}{
		{"word", "apple", 80 * time.Millisecond, func(t *testing.T, list []pmsDomain.Product, total int64) {
			assert.Contains(t, strings.ToLower(list[0].Name), "apples")
		}},
		{"prefix", "app", 80 * time.Millisecond, func(t *testing.T, list []pmsDomain.Product, total int64) {
			assert.Contains(t, strings.ToLower(list[0].Name), "app")
		}},
		{"typo", "aplpe", 200 * time.Millisecond, func(t *testing.T, list []pmsDomain.Product, total int64) {}},
		{"code", code, 80 * time.Millisecond, func(t *testing.T, list []pmsDomain.Product, total int64) {
			assert.Equal(t, codeOwner, list[0].ID, "the SKU's product comes first")
		}},
		{"barcode", barcode, 80 * time.Millisecond, func(t *testing.T, list []pmsDomain.Product, total int64) {
			assert.Equal(t, codeOwner, list[0].ID, "the SKU's product comes first")
		}},
		{"words", "gr app", 200 * time.Millisecond, func(t *testing.T, list []pmsDomain.Product, total int64) {
			assert.True(t, strings.HasPrefix(list[0].Name, "Green apples"), list[0].Name)
		}},
	} {
		search := tc.search
		filter := pmsDomain.ProductFilter{Search: &search, Limit: 40}
		run := func(ctx context.Context) error {
			list, total, err := repo.List(ctx, filter)
			if err == nil && assert.NotEmpty(t, list, tc.name) {
				tc.check(t, list, total)
			}
			return err
		}
		require.NoError(t, tenant.WithTenant(ctx, app, run)) // warm
		start := time.Now()
		require.NoError(t, tenant.WithTenant(ctx, app, run))
		took := time.Since(start)
		t.Logf("search %s %q: %s", tc.name, tc.search, took)
		assertNotSlow(t, took, tc.usual, tc.name)
		if atVolume {
			explainAnalyze(t, ctx, app, tc.name, run)
		}

		plans := queryPlans(t, ctx, app, run)
		assertNoSeqScan(t, plans, "products", "skus", "variants", "barcode_aliases", "scale_code_aliases")
	}

	// The search functions' own conditions (product_search_ids and
	// product_code_search_ids, run as their owner, outside the policies)
	// can each be read through a trigram index. Which index the planner
	// picks at a few rows is its own choice: only bitmap scans, which need
	// a condition an index serves, are allowed here.
	for _, c := range []struct{ table, cond, index string }{
		{"products", `immutable_unaccent(name) ILIKE '%aplpe%'`, "idx_products_name_trgm"},
		{"products", `immutable_unaccent(name) % 'aplpe'`, "idx_products_name_trgm"},
		{"products", `'aplpe' <% immutable_unaccent(name)`, "idx_products_name_trgm"},
		{"products", `immutable_unaccent(name) ILIKE '% gr%'`, "idx_products_name_trgm"},
		{"products", `product_translation_names(translations) ILIKE '%"gr%'`, "idx_products_translation_names_trgm"},
		{"products", `immutable_unaccent(slug) ILIKE '%aplpe%'`, "idx_products_slug_trgm"},
		{"products", `product_translation_names(translations) ILIKE '%aplpe%'`, "idx_products_translation_names_trgm"},
		{"skus", `sku_code ILIKE '%SKU-000500%'`, "idx_skus_sku_code_trgm"},
		{"skus", `barcode ILIKE '%SKU-000500%'`, "idx_skus_barcode_trgm"},
		{"skus", `scale_code ILIKE '%SKU-000500%'`, "idx_skus_scale_code_trgm"},
		{"barcode_aliases", `code ILIKE '%SKU-000500%'`, "idx_barcode_aliases_code_trgm"},
		{"scale_code_aliases", `code ILIKE '%SKU-000500%'`, "idx_scale_code_aliases_code_trgm"},
	} {
		var lines []string
		require.NoError(t, gdb.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`SET LOCAL enable_seqscan = off; SET LOCAL enable_indexscan = off; SET LOCAL enable_indexonlyscan = off`).Error; err != nil {
				return err
			}
			return tx.Raw(`EXPLAIN SELECT id FROM ` + c.table + ` WHERE ` + c.cond).Scan(&lines).Error
		}))
		plan := strings.Join(lines, "\n")
		assert.Contains(t, plan, "Bitmap Index Scan on "+c.index, "%s\n%s", c.cond, plan)
	}
}
