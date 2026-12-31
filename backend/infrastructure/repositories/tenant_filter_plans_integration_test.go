//go:build integration

package repositories_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/journal"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/parties"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// The RLS policy on a tenant table is "bypass OR tenant_id = the tenant".
// Its OR keeps the planner from using it as an index condition, so a list
// that relies on RLS alone reads every shop's rows. These checks run as
// the app role, where RLS is in the plan, and fail when a hot list reads
// one of its tables without an index condition: a sequential scan, or an
// index walked from start to end with the tenant only as a filter.

// scanNode matches a plan node that reads a table, and names it.
var scanNode = regexp.MustCompile(`(Seq Scan|Index Scan|Index Only Scan|Bitmap Heap Scan)(?: Backward)?(?: using \S+)? on (\S+)`)

// partialPredicate matches a condition that is only a partial index's own
// predicate ("x IS NOT NULL"): it narrows nothing to the tenant, so the
// scan still walks the whole index.
var partialPredicate = regexp.MustCompile(`^(Index|Recheck) Cond: \(\w+ IS (NOT )?NULL\)$`)

// indexCondMisses lists the reads of one of tables, in plans, that have no
// index condition (Index Cond, or Recheck Cond for a bitmap scan).
func indexCondMisses(plans []string, tables ...string) []string {
	watched := map[string]bool{}
	for _, table := range tables {
		watched[table] = true
	}
	var misses []string
	for _, p := range plans {
		lines := strings.Split(p, "\n")
		for i, line := range lines {
			m := scanNode.FindStringSubmatch(line)
			if m == nil || !watched[m[2]] {
				continue
			}
			indent := len(line) - len(strings.TrimLeft(line, " "))
			cond := false
			for _, detail := range lines[i+1:] {
				trimmed := strings.TrimLeft(detail, " ")
				if strings.HasPrefix(trimmed, "->") || len(detail)-len(trimmed) <= indent {
					break
				}
				if (strings.HasPrefix(trimmed, "Index Cond:") || strings.HasPrefix(trimmed, "Recheck Cond:")) &&
					!partialPredicate.MatchString(trimmed) {
					cond = true
				}
			}
			if m[1] == "Seq Scan" || !cond {
				misses = append(misses, m[1]+" on "+m[2]+" without an index condition:\n"+p)
			}
		}
	}
	return misses
}

// assertIndexCond fails when a plan reads one of tables without an index
// condition.
func assertIndexCond(t *testing.T, plans []string, tables ...string) {
	t.Helper()
	for _, miss := range indexCondMisses(plans, tables...) {
		assert.Fail(t, miss)
	}
}

func TestHotLists_ReadOnlyTheirTenantThroughAnIndex(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	_, ctx := newTestTenant()
	search := "x"

	cases := []struct {
		name   string
		tables []string
		read   func(ctx context.Context) error
	}{
		{"sales orders", []string{"sales_orders"}, func(ctx context.Context) error {
			repo := repositories.NewSalesOrderRepo(app)
			if _, _, err := repo.List(ctx, omsDomain.ListSalesOrdersFilter{Limit: 50}); err != nil {
				return err
			}
			if _, err := repo.Count(ctx, omsDomain.ListSalesOrdersFilter{}); err != nil {
				return err
			}
			if _, err := repo.CountByDeliveryDay(ctx, omsDomain.ListSalesOrdersFilter{}); err != nil {
				return err
			}
			_, err := repo.Search(ctx, search, 20)
			return err
		}},
		{"customers", []string{"customers"}, func(ctx context.Context) error {
			repo := repositories.NewCustomerRepo(app)
			if _, err := repo.List(ctx); err != nil {
				return err
			}
			_, err := repo.Search(ctx, search, 20)
			return err
		}},
		{"products", []string{"products"}, func(ctx context.Context) error {
			repo := repositories.NewProductRepo(app)
			if _, _, err := repo.List(ctx, pmsDomain.ProductFilter{Limit: 50}); err != nil {
				return err
			}
			if _, _, err := repo.List(ctx, pmsDomain.ProductFilter{Limit: 50, Search: &search}); err != nil {
				return err
			}
			_, err := repo.CountByCategory(ctx, pmsDomain.ProductFilter{})
			return err
		}},
		{"incoming documents", []string{"incoming_documents"}, func(ctx context.Context) error {
			repo := repositories.NewIncomingDocumentRepo(app)
			if _, err := repo.List(ctx, incoming.Filter{}); err != nil {
				return err
			}
			_, err := repo.List(ctx, incoming.Filter{Query: search})
			return err
		}},
		{"bank transactions", []string{"bank_transactions"}, func(ctx context.Context) error {
			repo := repositories.NewBankingRepo(app)
			if _, _, err := repo.ListTransactions(ctx, banking.Filter{}); err != nil {
				return err
			}
			_, _, err := repo.ListTransactions(ctx, banking.Filter{State: "open", Text: search})
			return err
		}},
		{"quotes", []string{"quotes"}, func(ctx context.Context) error {
			repo := repositories.NewQuoteRepo(app)
			if _, _, err := repo.List(ctx, quotes.ListFilter{Limit: 50}); err != nil {
				return err
			}
			_, _, err := repo.List(ctx, quotes.ListFilter{Limit: 50, Search: search})
			return err
		}},
		{"journal", []string{"journal_entries"}, func(ctx context.Context) error {
			_, _, err := repositories.NewJournalRepo(app).List(ctx, journal.Filter{})
			return err
		}},
		{"purchase orders", []string{"purchase_orders"}, func(ctx context.Context) error {
			_, err := repositories.NewPurchaseOrderRepo(app).List(ctx)
			return err
		}},
		{"suppliers", []string{"suppliers"}, func(ctx context.Context) error {
			repo := repositories.NewSupplierRepo(app)
			if _, err := repo.List(ctx); err != nil {
				return err
			}
			_, err := repo.Search(ctx, search, 20)
			return err
		}},
		{"parties", []string{"customers", "suppliers", "moneybird_import_links", "external_refs"}, func(ctx context.Context) error {
			repo := repositories.NewPartyRepo(app)
			if _, err := repo.All(ctx, parties.Customer); err != nil {
				return err
			}
			_, err := repo.All(ctx, parties.Supplier)
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertIndexCond(t, queryPlans(t, ctx, app, c.read), c.tables...)
		})
	}
}

// The checks must catch a list that leaves the tenant to RLS.
func TestAssertIndexCond_CatchesAListLeftToRLS(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	_, ctx := newTestTenant()

	plans := queryPlans(t, ctx, app, func(ctx context.Context) error {
		var ids []string
		return tx(ctx).Raw(`SELECT id FROM invoices ORDER BY issue_date DESC NULLS FIRST, number DESC NULLS FIRST, created_at DESC, id DESC LIMIT 50`).Scan(&ids).Error
	})
	assert.Len(t, indexCondMisses(plans, "invoices"), 1, "an invoice list without the tenant passed:\n%s", plans[0])
}
