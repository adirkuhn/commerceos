//go:build integration

package repositories_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	apptax "github.com/adirkuhn/commerceos/application/tax"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// missingLinesWoo answers GetOrder from its orders by id; both runs of a
// concurrent test may ask.
type missingLinesWoo struct {
	integrationsDomain.WooClient
	orders  map[string]integrationsDomain.WooOrder
	mu      sync.Mutex
	fetched []string
}

func (w *missingLinesWoo) GetOrder(_ context.Context, id string) (*integrationsDomain.WooOrder, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fetched = append(w.fetched, id)
	o := w.orders[id]
	return &o, nil
}

func (w *missingLinesWoo) ClientFor(context.Context, string) (integrationsDomain.WooClient, error) {
	return w, nil
}

// The backfill adds the lines the first import dropped, keeping totals
// and stock -- even when two runs overlap -- and leaves alone what it
// cannot explain.
func TestBackfillOrderMissingLines_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)
	connID := seedConnectionOf(t, db, ctx, integrationsDomain.ProviderWooCommerce)
	codeRepo := repositories.NewVATCodeRepo(db)
	codes := []vat.Code{
		{TenantID: tid, Key: "sales_low", Name: "9%", Kind: vat.Sales, RateBasisPoints: 900, Boxes: []string{"1b"}, Active: true, IsDefault: true},
		{TenantID: tid, Key: "sales_zero", Name: "0%", Kind: vat.Sales, RateBasisPoints: 0, Boxes: []string{"1e"}, Active: true, Position: 1},
	}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return codeRepo.CreateAll(ctx, codes) }))
	low := codes[0].ID
	orders := repositories.NewSalesOrderRepo(db)
	lines := repositories.NewSalesOrderLineItemRepo(db)
	originRepo := repositories.NewSalesOrderOriginRepo(db)

	cheese := omsDomain.SalesOrderLineItem{SKUID: &skuID, Name: "Cheese", Quantity: 1, TotalMinorUnits: 1000, TotalTaxMinorUnits: 90, VATCodeID: &low}
	wooCheese := integrationsDomain.WooOrderLineItem{Name: "Cheese", Quantity: 1, Price: "10", Subtotal: "10.00", SubtotalTax: "0.90", Total: "10.00", TotalTax: "0.90"}
	wooWine := integrationsDomain.WooOrderLineItem{Name: "Old wine", Quantity: 2, Price: "10", Subtotal: "20.00", SubtotalTax: "1.80", Total: "20.00", TotalTax: "1.80"}
	done := omsDomain.SalesOrderStatusCompleted
	type seed struct {
		id     string
		status omsDomain.SalesOrderStatus
		total  int64
		tax    int64
		lines  []omsDomain.SalesOrderLineItem
		woo    integrationsDomain.WooOrder
	}
	seeds := map[string]*seed{
		"dropped": {status: done, total: 3270, tax: 270, lines: []omsDomain.SalesOrderLineItem{cheese},
			woo: integrationsDomain.WooOrder{Total: "32.70", LineItems: []integrationsDomain.WooOrderLineItem{wooCheese, wooWine}}},
		// No goods at all, its shipping charged and lined at 0%.
		"empty": {status: done, total: 2725, tax: 180, lines: []omsDomain.SalesOrderLineItem{{Kind: omsDomain.LineKindShipping, Name: "PostNL", Quantity: 1, TotalMinorUnits: 545}},
			woo: integrationsDomain.WooOrder{Total: "27.25", LineItems: []integrationsDomain.WooOrderLineItem{wooWine}}},
		// Its cheese has another SKU in Woo by now, and the meat was sold by
		// weight.
		"renumbered": {status: done, total: 2535, tax: 209, lines: []omsDomain.SalesOrderLineItem{{Name: "Cheese", SKUCode: "CH-1", Quantity: 1, TotalMinorUnits: 1000, TotalTaxMinorUnits: 90, VATCodeID: &low}},
			woo: integrationsDomain.WooOrder{Total: "25.35", LineItems: []integrationsDomain.WooOrderLineItem{
				{Name: "Cheese", SKU: "CH-2", Quantity: 1, Price: "10", Subtotal: "10.00", SubtotalTax: "0.90", Total: "10.00", TotalTax: "0.90"},
				{Name: "Meat by the kilo", Quantity: 0, Price: "0", Subtotal: "13.26", SubtotalTax: "1.19", Total: "13.26", TotalTax: "1.19"}}}},
		"fine": {status: done, total: 1090, tax: 90, lines: []omsDomain.SalesOrderLineItem{cheese}},
		"open": {status: omsDomain.SalesOrderStatusProcessing, total: 3270, tax: 270, lines: []omsDomain.SalesOrderLineItem{cheese},
			woo: integrationsDomain.WooOrder{Total: "32.70", LineItems: []integrationsDomain.WooOrderLineItem{wooCheese, wooWine}}},
		"total": {status: done, total: 3270, tax: 270, lines: []omsDomain.SalesOrderLineItem{cheese},
			woo: integrationsDomain.WooOrder{Total: "10.90", LineItems: []integrationsDomain.WooOrderLineItem{wooCheese}}},
		"changed": {status: done, total: 3270, tax: 270, lines: []omsDomain.SalesOrderLineItem{{Name: "Bread", Quantity: 1, TotalMinorUnits: 100}},
			woo: integrationsDomain.WooOrder{Total: "32.70", LineItems: []integrationsDomain.WooOrderLineItem{wooCheese, wooWine}}},
		"unclear": {status: done, total: 1200, tax: 90, lines: []omsDomain.SalesOrderLineItem{cheese},
			woo: integrationsDomain.WooOrder{Total: "12.00", LineItems: []integrationsDomain.WooOrderLineItem{wooCheese}}},
	}
	woo := &missingLinesWoo{orders: map[string]integrationsDomain.WooOrder{}}
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		for name, s := range seeds {
			o := omsDomain.SalesOrder{TenantID: tid, Number: name, WarehouseID: warehouseID, Status: s.status, CurrencyCode: "EUR",
				TotalMinorUnits: s.total, TaxTotalMinorUnits: s.tax, OccurredAt: now, CreatedAt: now, UpdatedAt: now}
			if err := orders.Create(ctx, &o); err != nil {
				return err
			}
			s.id = o.ID
			for _, l := range s.lines {
				l.TenantID, l.SalesOrderID, l.CreatedAt = tid, o.ID, now
				if err := lines.Create(ctx, &l); err != nil {
					return err
				}
			}
			woo.orders["woo-"+name] = s.woo
			if err := originRepo.Save(ctx, &integrationsDomain.SalesOrderOrigin{TenantID: tid, SalesOrderID: o.ID, Origin: integrationsDomain.OriginWooCommerce,
				ConnectionID: &connID, ExternalOrderID: "woo-" + name, CreatedAt: now}); err != nil {
				return err
			}
		}
		return nil
	}))

	outbox := repositories.NewOutboxRepository(db)
	uc := appchannels.NewBackfillOrderMissingLinesUseCase(db, orders, orders, lines, repositories.NewSKURepo(db), appintegrations.NewSalesOrderOrigins(originRepo), woo,
		apptax.NewSalesLineCodes(codeRepo, repositories.NewExternalTaxClassLinkRepo(db), postingapp.NewOrderProblems(repositories.NewPostingRepo(db), outbox, nil)), outbox)

	// A caller that gave up and called again while the first still runs.
	var results [2]*appchannels.BackfillOrderMissingLinesResult
	var errs [2]error
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = uc.Execute(ctx, appchannels.BackfillOrderMissingLinesInput{})
		}()
	}
	wg.Wait()
	for i := range results {
		require.NoError(t, errs[i])
		assert.Empty(t, results[i].Errors)
	}
	assert.Equal(t, 3, results[0].LinesCreated+results[1].LinesCreated, "never twice")
	assert.Equal(t, 3, results[0].UnlinkedLines+results[1].UnlinkedLines)
	assert.NotContains(t, woo.fetched, "woo-fine")

	again, err := uc.Execute(ctx, appchannels.BackfillOrderMissingLinesInput{})
	require.NoError(t, err)
	assert.Equal(t, 4, again.Processed, "only what it left alone")
	assert.Zero(t, again.LinesCreated)
	assert.Empty(t, again.NextCursor)
	assert.ElementsMatch(t, []appchannels.StillOffTotal{
		{Number: "open", Reason: appchannels.OffTotalOrderOpen, OffByMinorUnits: 2180},
		{Number: "total", Reason: appchannels.OffTotalTotalDiffers, OffByMinorUnits: 2180},
		{Number: "changed", Reason: appchannels.OffTotalLinesChanged, OffByMinorUnits: 3170},
		{Number: "unclear", Reason: appchannels.OffTotalUnexplained, OffByMinorUnits: 110},
	}, again.StillOff)

	read := func(name string) (goods, charges []omsDomain.SalesOrderLineItem, order *omsDomain.SalesOrder) {
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			all, err := lines.ListAllBySalesOrder(ctx, seeds[name].id)
			if err != nil {
				return err
			}
			goods, charges = omsDomain.SplitLines(all)
			order, err = orders.FindByID(ctx, seeds[name].id)
			return err
		}))
		return goods, charges, order
	}

	goods, _, order := read("dropped")
	require.Len(t, goods, 2)
	added := goods[1]
	assert.Equal(t, "Old wine", added.Name)
	assert.Equal(t, int64(2), added.Quantity)
	assert.Equal(t, int64(2180), added.TotalInclTax())
	assert.Equal(t, low, *added.VATCodeID)
	assert.Nil(t, added.SKUID)
	assert.Equal(t, omsDomain.StockStatusDecremented, added.StockStatus, "it owes no stock")
	assert.Equal(t, int64(3270), order.TotalMinorUnits, "the total stays")
	assert.Equal(t, int64(270), order.TaxTotalMinorUnits, "Woo's VAT already held the line's")
	assert.False(t, order.NeedsSKUReview, "an old sale is no work to do")
	assert.False(t, order.NeedsStockReview)

	goods, charges, order := read("empty")
	require.Len(t, goods, 1)
	require.Len(t, charges, 1)
	assert.Equal(t, int64(545), charges[0].TotalInclTax(), "the shipping paid stays")
	assert.Equal(t, int64(45), charges[0].TotalTaxMinorUnits, "the goods' 9% taken out of it")
	assert.Equal(t, low, *charges[0].VATCodeID)
	assert.Equal(t, int64(2725), order.TotalMinorUnits)
	assert.Equal(t, int64(180+45), order.TaxTotalMinorUnits)

	goods, _, order = read("renumbered")
	require.Len(t, goods, 2, "the cheese is not added again")
	assert.Equal(t, int64(1), goods[1].Quantity)
	assert.Equal(t, int64(1326), goods[1].PriceMinorUnits)
	assert.Equal(t, int64(1445), goods[1].TotalInclTax())
	assert.Equal(t, int64(2535), order.TotalMinorUnits)

	goods, _, _ = read("open")
	assert.Len(t, goods, 1)

	var movements int64
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		return tx.Raw("SELECT count(*) FROM stock_movements WHERE tenant_id = ?", tid).Scan(&movements).Error
	}))
	assert.Zero(t, movements, "no stock moves")
}
