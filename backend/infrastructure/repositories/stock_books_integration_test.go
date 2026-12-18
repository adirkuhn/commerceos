//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	stockbooksapp "github.com/adirkuhn/commerceos/application/stockbooks"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestStockBooks_DaysPostAtCostAndTheValuationMatchesTheLedger runs the
// stock books on real repositories: a purchase order receipt, a sale, its
// restock and a write-off post per day; the supplier's invoice clears
// goods received with a price difference; the valuation equals the stock
// account.
func TestStockBooks_DaysPostAtCostAndTheValuationMatchesTheLedger(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
	_, lineItemID := seedSalesOrderWithLineItemForPackingDB(t, gdb, ctx, skuID, warehouseID)
	poID := seedPurchaseOrderForBookingDB(t, gdb, ctx, warehouseID)
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	d1, d2 := start.Add(10*time.Hour), start.AddDate(0, 0, 1).Add(11*time.Hour)

	journalRepo := repositories.NewJournalRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	setups := repositories.NewLedgerSetupRepo(gdb)
	settingsRepo := repositories.NewTenantSettingsRepo(gdb)
	docRepo := repositories.NewIncomingDocumentRepo(gdb)
	stock := repositories.NewStockBooksRepo(gdb)
	outbox := &eventrecordtest.Outbox{}
	poster := journalapp.NewPoster(journalRepo, ledgerRepo, repositories.NewPeriodsRepo(gdb), outbox)
	svc := postingapp.NewService(postingapp.Deps{
		DB: gdb, Poster: poster, Entries: journalRepo, Index: repositories.NewPostingRepo(gdb),
		Chart: ledgerRepo, Setups: setups, Settings: settingsRepo, Invoices: repositories.NewInvoiceRepo(gdb), Documents: docRepo,
		Bank: repositories.NewBankingRepo(gdb), Matches: repositories.NewBankingRepo(gdb), Stock: stock, Outbox: outbox,
	})
	books := stockbooksapp.NewService(stockbooksapp.Deps{DB: gdb, Store: stock, Chart: ledgerRepo, Setups: setups,
		Settings: settingsRepo, Poster: poster, Outbox: outbox})

	var docID string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		exec := func(q string, args ...any) { require.NoError(t, tx(ctx).Exec(q, args...).Error) }
		one := func(q string, args ...any) string {
			var id string
			require.NoError(t, tx(ctx).Raw(q, args...).Scan(&id).Error)
			return id
		}
		require.NoError(t, settingsRepo.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: tid, DefaultCurrency: "EUR", Language: "en"}))
		plan, err := ledger.Plan("", nil, "en")
		require.NoError(t, err)
		for i := range plan {
			plan[i].TenantID = tid
		}
		require.NoError(t, ledgerRepo.CreateAll(ctx, plan))
		require.NoError(t, setups.Save(ctx, ledger.Setup{TenantID: tid, SetUpAt: start}))

		// Stock from before the start: 2 units, costed at 400 from August.
		exec(`INSERT INTO sku_cost_price_history (tenant_id, sku_id, cost_price_minor_units, recommended_price_minor_units, occurred_on)
			VALUES (?, ?, 400, 0, '2026-08-01')`, tid, skuID)
		exec(`INSERT INTO stock_movements (tenant_id, sku_id, warehouse_id, type, quantity_delta, occurred_at, created_at)
			VALUES (?, ?, ?, 'receipt', 2, '2026-08-15', now())`, tid, skuID, warehouseID)

		// Day 1: 10 received on the purchase order at 450 each; 3 sold at 420.
		poLine := one(`INSERT INTO purchase_order_line_items (tenant_id, purchase_order_id, sku_id, quantity) VALUES (?, ?, ?, 10) RETURNING id`, tid, poID, skuID)
		batch := one(`INSERT INTO batches (tenant_id, sku_id, warehouse_id, purchase_order_line_item_id, landed_cost_minor_units, received_at)
			VALUES (?, ?, ?, ?, 450, ?) RETURNING id`, tid, skuID, warehouseID, poLine, d1)
		exec(`INSERT INTO stock_movements (tenant_id, sku_id, warehouse_id, batch_id, type, quantity_delta, occurred_at, created_at)
			VALUES (?, ?, ?, ?, 'receipt', 10, ?, now())`, tid, skuID, warehouseID, batch, d1)
		sale := one(`INSERT INTO stock_movements (tenant_id, sku_id, warehouse_id, type, quantity_delta, occurred_at, created_at)
			VALUES (?, ?, ?, 'sale', -3, ?, now()) RETURNING id`, tid, skuID, warehouseID, d1)
		exec(`INSERT INTO sales_order_line_item_stock_movements (tenant_id, sales_order_line_item_id, stock_movement_id, quantity_delta)
			VALUES (?, ?, ?, -3)`, tid, lineItemID, sale)
		exec(`UPDATE sales_order_line_items SET cost_at_sale_minor_units = 420 WHERE id = ?`, lineItemID)

		// Day 2: one of the sold units comes back; one is written off at the
		// day's cost price (430).
		exec(`INSERT INTO sku_cost_price_history (tenant_id, sku_id, cost_price_minor_units, recommended_price_minor_units, occurred_on)
			VALUES (?, ?, 430, 0, ?)`, tid, skuID, d2.Format(time.DateOnly))
		exec(`INSERT INTO stock_movements (tenant_id, sku_id, warehouse_id, type, quantity_delta, occurred_at, created_at, reverses_movement_id)
			VALUES (?, ?, ?, 'adjustment', 1, ?, now(), ?)`, tid, skuID, warehouseID, d2, sale)
		exec(`INSERT INTO stock_movements (tenant_id, sku_id, warehouse_id, type, quantity_delta, occurred_at, created_at)
			VALUES (?, ?, ?, 'damaged', -1, ?, now())`, tid, skuID, warehouseID, d2)

		// The supplier invoices the goods at 4,600 net.
		rec := one(`INSERT INTO receiving_records (tenant_id, purchase_order_id, invoice_file_url) VALUES (?, ?, 'x') RETURNING id`, tid, poID)
		supplier := one(`SELECT supplier_id FROM purchase_orders WHERE id = ?`, poID)
		vat0 := one(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, 'None', 'purchase', 0) RETURNING id`, tid)
		date, now := d2, time.Now().UTC()
		doc := &incoming.Document{TenantID: tid, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, DocumentDate: &date, SupplierID: &supplier,
			Currency: "EUR", Reference: "F-1", ReceivingRecordID: &rec, CreatedAt: now, UpdatedAt: now,
			Lines: []incoming.Line{{Description: "Goods", QuantityMilli: 1000, UnitPriceMinor: 4600, VATCodeID: &vat0}}}
		require.NoError(t, docRepo.Create(ctx, doc))
		require.NoError(t, doc.Book(now))
		require.NoError(t, docRepo.Update(ctx, doc))
		docID = doc.ID
		return nil
	}))

	// Off: no stock days, and the invoice books as before.
	n, err := svc.SyncAll(ctx, false, posting.StockDay)
	require.NoError(t, err)
	assert.Zero(t, n)

	_, err = books.Enable(ctx, start, nil)
	require.NoError(t, err)
	n, err = svc.SyncAll(ctx, false)
	require.NoError(t, err)
	assert.Zero(t, n, "no posting problems")

	balances := map[ledger.Role]int64{}
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		set, err := books.Get(ctx)
		require.NoError(t, err)
		for _, r := range ledger.StockRoles() {
			require.NotEmpty(t, set.Accounts[r].ID, "the chart got an account for %s", r)
		}
		for _, r := range ledger.StockRoles() {
			b, err := stock.Balance(ctx, set.Accounts[r].ID, start.AddDate(0, 0, 5))
			require.NoError(t, err)
			balances[r] = b
		}
		ids, err := repositories.NewPostingRepo(gdb).IDs(ctx, posting.StockDay, true)
		require.NoError(t, err)
		assert.Empty(t, ids, "every day moved is posted")
		e, err := journalRepo.LatestBySource(ctx, string(posting.StockDay), posting.DayID(start))
		require.NoError(t, err)
		require.NotNil(t, e)
		assert.Equal(t, journal.KindAuto, e.Kind)
		return nil
	}))
	// Received 10 x 450 = 4500; sold 3 x 420 = 1260; restocked 420;
	// written off 430.
	assert.Equal(t, int64(4500-1260+420-430), balances[ledger.RoleStock])
	assert.Equal(t, int64(1260-420), balances[ledger.RoleCostOfSales])
	assert.Equal(t, int64(430), balances[ledger.RoleStockDifferences])
	assert.Equal(t, int64(0), balances[ledger.RoleGoodsReceived], "the invoice cleared what was received")
	assert.Equal(t, int64(100), balances[ledger.RolePriceDifferences], "invoiced 4600 for goods received at 4500")
	_ = docID

	// Opening stock: the 2 units from before the start at 400.
	opening, err := books.Opening(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(800), opening.Total)
	var equity string
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		chart, err := ledgerRepo.List(ctx)
		for _, a := range chart {
			if a.Role == ledger.RoleResult {
				equity = a.ID
			}
		}
		return err
	}))
	_, err = books.PostOpening(ctx, equity)
	require.NoError(t, err)

	// On hand after day 2: 2 + 10 - 3 + 1 - 1 = 9 at 430 = 3870; booked
	// 800 + 3230 = 4030; the difference is the cost price change.
	v, err := books.Valuation(ctx, start.AddDate(0, 0, 5))
	require.NoError(t, err)
	require.Len(t, v.Rows, 1)
	assert.Equal(t, int64(9), v.Rows[0].Quantity)
	assert.Equal(t, skuID, v.Rows[0].SKUID, "each row names its SKU")
	assert.Equal(t, int64(3870), v.Total)
	require.NotNil(t, v.Booked)
	assert.Equal(t, int64(4030), *v.Booked)
	assert.Equal(t, int64(-160), *v.Difference())

	// Stopping reverses every stock day.
	_, err = books.Disable(ctx)
	require.NoError(t, err)
	_, err = svc.SyncAll(ctx, false)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		set, err := books.Get(ctx)
		require.NoError(t, err)
		b, err := stock.Balance(ctx, set.Accounts[ledger.RoleCostOfSales].ID, start.AddDate(0, 0, 5))
		require.NoError(t, err)
		assert.Zero(t, b)
		return nil
	}))
}
