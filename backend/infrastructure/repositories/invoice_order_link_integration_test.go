//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestInvoiceRepo_LinksAnOrderToTheSaleRecordedForIt(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
		order := func(source, ext, number string) string {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, warehouse_id, currency_code,
				occurred_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'EUR', now(), now(), now()) RETURNING id`,
				tenantID, source, ext, number, warehouseID).Scan(&id).Error)
			return id
		}
		external := func(number, ref string) string {
			var id string
			require.NoError(t, tx(ctx).Raw(`INSERT INTO invoices (tenant_id, currency, status, number, reference, issue_date, due_date, external)
				VALUES (?, 'EUR', 'issued', ?, ?, '2026-07-01', '2026-07-01', TRUE) RETURNING id`, tenantID, number, ref).Scan(&id).Error)
			return id
		}
		pos := order("pos", "POS-1700000000001", "POS-1700000000001")
		web := order("woocommerce", "991", "1234")
		dup1 := order("manual", "x-1", "77")
		dup2 := order("manual", "x-2", "77")

		number, ext, err := repo.OrderKeys(ctx, web)
		require.NoError(t, err)
		assert.Equal(t, [2]string{"1234", "991"}, [2]string{number, ext})

		sale := external("POS-1700000000001", "POS-1700000000001")
		webSale := external("2026-0001", "Order #1234")

		found, err := repo.OrdersByKeys(ctx, []string{"POS-1700000000001", "1234", "991", "77", "none"})
		require.NoError(t, err)
		byKey := map[string][]invoices.OrderKeyMatch{}
		for _, m := range found {
			byKey[m.Key] = append(byKey[m.Key], m)
		}
		assert.Equal(t, []invoices.OrderKeyMatch{{Key: "POS-1700000000001", OrderID: pos}}, byKey["POS-1700000000001"], "number and id the same: one match")
		assert.Equal(t, web, byKey["1234"][0].OrderID, "by number")
		assert.Equal(t, web, byKey["991"][0].OrderID, "by its id where it came from")
		assert.ElementsMatch(t, []string{dup1, dup2}, []string{byKey["77"][0].OrderID, byKey["77"][1].OrderID})
		assert.Empty(t, byKey["none"])

		got, err := repo.UnlinkedExternalByReference(ctx, invoices.OrderReferences("1234", "991"), 2)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, webSale, got[0].ID)

		ok, err := repo.LinkOrder(ctx, webSale, web)
		require.NoError(t, err)
		assert.True(t, ok)
		inv, err := repo.FindBySalesOrder(ctx, web)
		require.NoError(t, err)
		assert.Equal(t, webSale, inv.ID, "the external invoice is the order's now")
		got, err = repo.UnlinkedExternalByReference(ctx, invoices.OrderReferences("1234"), 2)
		require.NoError(t, err)
		assert.Empty(t, got, "linked: not found again")

		ok, err = repo.LinkOrder(ctx, sale, web)
		require.NoError(t, err)
		assert.False(t, ok, "the order has its invoice")
		found, err = repo.OrdersByKeys(ctx, []string{"1234"})
		require.NoError(t, err)
		assert.Equal(t, webSale, found[0].InvoiceID, "with the invoice it has")
		return nil
	}))
}

// TestInvoiceRepo_OrderLookupsFastAtVolume guards the plans: the import
// asks for a batch of 100 references at a time over thousands of orders
// and invoices, and every new order asks for its recorded sale.
func TestInvoiceRepo_OrderLookupsFastAtVolume(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewInvoiceRepo(gdb)
	tenantID, ctx := newTestTenant()
	n := volume(8000, 600)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
		require.NoError(t, tx(ctx).Exec(`INSERT INTO sales_orders (tenant_id, source, external_order_id, number, warehouse_id, currency_code,
				occurred_at, created_at, updated_at)
			SELECT ?, 'pos', 'POS-' || g, 'POS-' || g, ?, 'EUR', now(), now(), now() FROM generate_series(1, ?) g`, tenantID, warehouseID, n).Error)
		return tx(ctx).Exec(`INSERT INTO invoices (tenant_id, currency, status, number, reference, issue_date, due_date, external)
			SELECT ?, 'EUR', 'issued', 'EXT-' || g, 'POS-' || (g + ?), '2026-07-01', '2026-07-01', TRUE FROM generate_series(1, ?) g`,
			tenantID, n, n).Error
	}))
	keys := make([]string, 100)
	for i := range keys {
		keys[i] = fmt.Sprintf("POS-%d", i*(n/100)+1)
	}

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		return tx(ctx).Exec(`ANALYZE sales_orders; ANALYZE invoices`).Error
	}))

	// A sequential scan of either table made each call several ms.
	plans := queryPlans(t, ctx, gdb, func(ctx context.Context) error {
		found, err := repo.OrdersByKeys(ctx, keys)
		require.NoError(t, err)
		require.Len(t, found, 100)
		got, err := repo.UnlinkedExternalByReference(ctx, invoices.OrderReferences(fmt.Sprintf("POS-%d", n+1)), 2)
		require.NoError(t, err)
		require.Len(t, got, 1)
		return nil
	})
	assertNoSeqScan(t, plans, "sales_orders", "invoices")

	start := time.Now()
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		for range 30 {
			found, err := repo.OrdersByKeys(ctx, keys)
			require.NoError(t, err)
			require.Len(t, found, 100)
		}
		for i := range 100 {
			got, err := repo.UnlinkedExternalByReference(ctx, invoices.OrderReferences(fmt.Sprintf("POS-%d", n+i+1)), 2)
			require.NoError(t, err)
			require.Len(t, got, 1)
		}
		return nil
	}))
	assertNotSlow(t, time.Since(start), 1500*time.Millisecond, "30 batches of 100 order keys and 100 recorded-sale lookups over %d rows", n)
}
