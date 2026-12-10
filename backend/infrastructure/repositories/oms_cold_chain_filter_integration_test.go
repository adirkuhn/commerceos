//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestSalesOrderRepo_Integration_ColdChainFilter proves the picking/packing
// queues' frozen/regular split: an order is frozen when any line's product
// sits in a marked category or one below it; the frozen view runs by
// delivery date then slot. Read as the RLS-bound app role.
func TestSalesOrderRepo_Integration_ColdChainFilter(t *testing.T) {
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	appRepo := repositories.NewSalesOrderRepo(appDB)
	_, ctx := newTestTenant()
	now := time.Now()

	var frozenCat string
	ids := map[string]string{}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tid := tenant.IDFromContext(ctx)
		cats := repositories.NewCategoryRepo(db)
		frozen := &pmsDomain.Category{TenantID: tid, Name: "Frozen", Slug: "frozen"}
		if err := cats.Create(ctx, frozen); err != nil {
			return err
		}
		ice := &pmsDomain.Category{TenantID: tid, ParentID: &frozen.ID, Name: "Ice cream", Slug: "ice-cream"}
		bread := &pmsDomain.Category{TenantID: tid, Name: "Bread", Slug: "bread"}
		for _, c := range []*pmsDomain.Category{ice, bread} {
			if err := cats.Create(ctx, c); err != nil {
				return err
			}
		}
		frozenCat = frozen.ID

		sku := func(name string, category *string) (string, error) {
			p := &pmsDomain.Product{TenantID: tid, Name: name, Slug: name, CategoryID: category, Status: pmsDomain.ProductStatusActive, CreatedAt: now, UpdatedAt: now}
			if err := repositories.NewProductRepo(db).Create(ctx, p); err != nil {
				return "", err
			}
			v := &pmsDomain.Variant{TenantID: tid, ProductID: p.ID, Name: "Default", CreatedAt: now, UpdatedAt: now}
			if err := repositories.NewVariantRepo(db).Create(ctx, v); err != nil {
				return "", err
			}
			s := &pmsDomain.SKU{TenantID: tid, VariantID: v.ID, SKUCode: name, CurrencyCode: "EUR", Status: pmsDomain.SKUStatusActive, CreatedAt: now, UpdatedAt: now}
			return s.ID, repositories.NewSKURepo(db).Create(ctx, s)
		}
		iceSKU, err := sku("ice", &ice.ID)
		if err != nil {
			return err
		}
		breadSKU, err := sku("bread", &bread.ID)
		if err != nil {
			return err
		}
		w := &invDomain.Warehouse{TenantID: tid, Name: "W", Active: true, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewWarehouseRepo(db).Create(ctx, w); err != nil {
			return err
		}

		order := func(key string, delivery *omsDomain.LocalDelivery, skus ...string) error {
			o := omsDomain.SalesOrder{TenantID: tid, WarehouseID: w.ID, CurrencyCode: "EUR", Number: key,
				Status: omsDomain.SalesOrderStatusProcessing, OccurredAt: now, CreatedAt: now}
			o.BookLocalDelivery(delivery)
			if err := repositories.NewSalesOrderRepo(db).Create(ctx, &o); err != nil {
				return err
			}
			for i, s := range skus {
				s := s
				li := &omsDomain.SalesOrderLineItem{TenantID: tid, SalesOrderID: o.ID, SKUID: &s, Name: fmt.Sprintf("%s-%d", key, i), Quantity: 1, CreatedAt: now}
				if err := repositories.NewSalesOrderLineItemRepo(db).Create(ctx, li); err != nil {
					return err
				}
			}
			ids[key] = o.ID
			return nil
		}
		day := func(d, slot string) *omsDomain.LocalDelivery {
			date, _ := time.Parse(time.DateOnly, d)
			return &omsDomain.LocalDelivery{Date: date, Slot: omsDomain.DeliverySlot{Start: slot, End: "22:00"}}
		}
		for _, step := range []error{
			order("mixed-late", day("2026-12-13", "09:00"), breadSKU, iceSKU),
			order("frozen-early", day("2026-12-12", "14:00"), iceSKU),
			order("frozen-first", day("2026-12-12", "09:00"), iceSKU),
			order("bread", nil, breadSKU),
			order("unlinked", nil),
		} {
			if step != nil {
				return step
			}
		}
		return nil
	}))

	list := func(f *omsDomain.ColdChainFilter, sort omsDomain.SalesOrderSortField) ([]string, int64) {
		t.Helper()
		var out []string
		var count int64
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
			filter := omsDomain.ListSalesOrdersFilter{AwaitingPacking: true, ColdChain: f, SortBy: sort, SortDir: omsDomain.SortAsc}
			orders, _, err := appRepo.List(ctx, filter)
			if err != nil {
				return err
			}
			for _, o := range orders {
				out = append(out, o.Number)
			}
			count, err = appRepo.Count(ctx, filter)
			return err
		}))
		return out, count
	}

	frozen, count := list(&omsDomain.ColdChainFilter{CategoryIDs: []string{frozenCat}, Has: true}, omsDomain.SalesOrderSortDelivery)
	assert.Equal(t, []string{"frozen-first", "frozen-early", "mixed-late"}, frozen, "subcategory counts; by delivery date then slot")
	assert.Equal(t, int64(3), count)

	regular, _ := list(&omsDomain.ColdChainFilter{CategoryIDs: []string{frozenCat}, Has: false}, "")
	assert.ElementsMatch(t, []string{"bread", "unlinked"}, regular)

	none, _ := list(&omsDomain.ColdChainFilter{Has: true}, "")
	assert.Empty(t, none, "no cold-chain categories: nothing is frozen")
	everything, _ := list(&omsDomain.ColdChainFilter{Has: false}, "")
	assert.Len(t, everything, 5)
}
