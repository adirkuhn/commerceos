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
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestDeliveryInvoices_EachInvoiceClearsItsOwnDelivery: one purchase
// order arrives in two deliveries (60 units in March, 40 in April, 10.00
// each) and is invoiced per delivery. The March invoice charges 620.00, so
// its own entry has the 20.00 price difference; the April invoice clears
// its delivery exactly; goods received ends at zero.
func TestDeliveryInvoices_EachInvoiceClearsItsOwnDelivery(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	tid, ctx := newTestTenant()
	skuID, warehouseID := seedProductSKUWarehouse(t, gdb, ctx)
	poID := seedPurchaseOrderForBookingDB(t, gdb, ctx, warehouseID)
	otherPO := seedPurchaseOrderForBookingDB(t, gdb, ctx, warehouseID)
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	march, april := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC), time.Date(2026, 4, 8, 9, 0, 0, 0, time.UTC)

	journalRepo := repositories.NewJournalRepo(gdb)
	ledgerRepo := repositories.NewLedgerRepo(gdb)
	setups := repositories.NewLedgerSetupRepo(gdb)
	settingsRepo := repositories.NewTenantSettingsRepo(gdb)
	docRepo := repositories.NewIncomingDocumentRepo(gdb)
	deliveries := repositories.NewIncomingDeliveryRepo(gdb)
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

	var marchDoc, aprilDoc string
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

		poLine := one(`INSERT INTO purchase_order_line_items (tenant_id, purchase_order_id, sku_id, quantity) VALUES (?, ?, ?, 100) RETURNING id`, tid, poID, skuID)
		deliver := func(at time.Time, qty int) string {
			booking := one(`INSERT INTO bookings (tenant_id, purchase_order_id, status, started_at, completed_at) VALUES (?, ?, 'completed', ?, ?) RETURNING id`, tid, poID, at, at)
			batch := one(`INSERT INTO batches (tenant_id, sku_id, warehouse_id, purchase_order_line_item_id, landed_cost_minor_units, received_at)
				VALUES (?, ?, ?, ?, 1000, ?) RETURNING id`, tid, skuID, warehouseID, poLine, at)
			exec(`INSERT INTO stock_movements (tenant_id, sku_id, warehouse_id, batch_id, type, quantity_delta, occurred_at, created_at, booking_id)
				VALUES (?, ?, ?, ?, 'receipt', ?, ?, now(), ?)`, tid, skuID, warehouseID, batch, qty, at, booking)
			return booking
		}
		first, second := deliver(march, 60), deliver(april, 40)
		one(`INSERT INTO bookings (tenant_id, purchase_order_id, status, completed_at) VALUES (?, ?, 'completed', now()) RETURNING id`, tid, otherPO)

		list, err := deliveries.ForOrder(ctx, poID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, first, list[0].ID)
		assert.Equal(t, int64(60), list[0].Quantity)
		assert.Equal(t, int64(60000), list[0].Value)
		assert.Equal(t, int64(40000), list[1].Value)

		supplier := one(`SELECT supplier_id FROM purchase_orders WHERE id = ?`, poID)
		vat0 := one(`INSERT INTO vat_codes (tenant_id, name, kind, rate_basis_points) VALUES (?, 'None', 'purchase', 0) RETURNING id`, tid)
		invoice := func(ref string, at time.Time, delivery string, net int64) *incoming.Document {
			rec := one(`INSERT INTO receiving_records (tenant_id, purchase_order_id, invoice_file_url) VALUES (?, ?, 'x') RETURNING id`, tid, poID)
			date, now := at, time.Now().UTC()
			doc := &incoming.Document{TenantID: tid, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, DocumentDate: &date, SupplierID: &supplier,
				Currency: "EUR", Reference: ref, ReceivingRecordID: &rec, CreatedAt: now, UpdatedAt: now,
				Lines: []incoming.Line{{Description: "Goods", QuantityMilli: 1000, UnitPriceMinor: net, VATCodeID: &vat0}}}
			require.NoError(t, docRepo.Create(ctx, doc))
			require.NoError(t, doc.SetDelivery(&delivery, now))
			require.NoError(t, docRepo.Update(ctx, doc))
			return doc
		}
		m := invoice("F-M", march, first, 62000)
		a := invoice("F-A", april, second, 40000)
		for _, d := range []*incoming.Document{m, a} {
			require.NoError(t, d.Book(time.Now().UTC()))
			require.NoError(t, docRepo.Update(ctx, d))
		}
		marchDoc, aprilDoc = m.ID, a.ID

		// A booked invoice that names no delivery is the one to post again
		// when another invoice of the order names (or un-names) one.
		ids, err := deliveries.BookedWithoutDelivery(ctx, poID)
		require.NoError(t, err)
		assert.Empty(t, ids, "both name their delivery")
		rec := one(`INSERT INTO receiving_records (tenant_id, purchase_order_id, invoice_file_url) VALUES (?, ?, 'x') RETURNING id`, tid, poID)
		date, now := april, time.Now().UTC()
		loose := &incoming.Document{TenantID: tid, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, DocumentDate: &date, SupplierID: &supplier,
			Currency: "EUR", Reference: "F-X", ReceivingRecordID: &rec, CreatedAt: now, UpdatedAt: now,
			Lines: []incoming.Line{{Description: "Freight", QuantityMilli: 1000, UnitPriceMinor: 500, VATCodeID: &vat0}}}
		require.NoError(t, docRepo.Create(ctx, loose))
		ids, err = deliveries.BookedWithoutDelivery(ctx, poID)
		require.NoError(t, err)
		assert.Empty(t, ids, "a draft is not booked")
		require.NoError(t, loose.Book(now))
		require.NoError(t, docRepo.Update(ctx, loose))
		ids, err = deliveries.BookedWithoutDelivery(ctx, poID)
		require.NoError(t, err)
		assert.Equal(t, []string{loose.ID}, ids)
		return nil
	}))

	// Another order's delivery is refused by the database too.
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		d, err := docRepo.Get(ctx, aprilDoc)
		require.NoError(t, err)
		var other string
		require.NoError(t, tx(ctx).Raw(`SELECT id FROM bookings WHERE purchase_order_id = ?`, otherPO).Scan(&other).Error)
		d.DeliveryID = &other
		return docRepo.Update(ctx, d)
	})
	assert.ErrorIs(t, err, incoming.ErrUnknownDelivery)

	_, err = books.Enable(ctx, start, nil)
	require.NoError(t, err)
	n, err := svc.SyncAll(ctx, false)
	require.NoError(t, err)
	assert.Zero(t, n, "no posting problems")

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		set, err := books.Get(ctx)
		require.NoError(t, err)
		grni, price := set.Accounts[ledger.RoleGoodsReceived].ID, set.Accounts[ledger.RolePriceDifferences].ID
		sums := func(docID string) map[string]int64 {
			e, err := journalRepo.LatestBySource(ctx, string(posting.IncomingDocument), docID)
			require.NoError(t, err)
			require.NotNil(t, e)
			out := map[string]int64{}
			for _, l := range e.Lines {
				out[l.AccountID] += l.AmountMinor
			}
			return out
		}
		m, a := sums(marchDoc), sums(aprilDoc)
		assert.Equal(t, int64(60000), m[grni])
		assert.Equal(t, int64(2000), m[price], "the March invoice carries its own price difference")
		assert.Equal(t, int64(40000), a[grni])
		assert.Zero(t, a[price])
		b, err := stock.Balance(ctx, grni, april.AddDate(0, 0, 5))
		require.NoError(t, err)
		assert.Zero(t, b, "both deliveries are cleared")
		return nil
	}))
}
