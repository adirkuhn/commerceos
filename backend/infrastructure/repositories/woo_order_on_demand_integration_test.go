//go:build integration

package repositories_test

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// paidGuestOrder is a shop with one order a guest just paid; its number
// is not its id (an order-numbering plugin).
type paidGuestOrder struct {
	integrationsDomain.WooClient
	order integrationsDomain.WooOrder
}

func (s *paidGuestOrder) NewClient(string, string, string) (integrationsDomain.WooClient, error) {
	return s, nil
}
func (s *paidGuestOrder) GetOrder(_ context.Context, id string) (*integrationsDomain.WooOrder, error) {
	if id != strconv.Itoa(s.order.ID) {
		return nil, integrationsDomain.ErrWooRequestFailed
	}
	o := s.order
	return &o, nil
}
func (s *paidGuestOrder) SearchOrders(context.Context, string) ([]integrationsDomain.WooOrder, error) {
	return []integrationsDomain.WooOrder{s.order}, nil
}
func (s *paidGuestOrder) ListOrders(_ context.Context, page, _ int, _ *time.Time) ([]integrationsDomain.WooOrder, error) {
	if page > 1 {
		return nil, nil
	}
	return []integrationsDomain.WooOrder{s.order}, nil
}

type letAll struct{}

func (letAll) Allow(string) bool { return true }

// #384: the customer taps for their WhatsApp link while the scheduled
// import comes by: both import the order, through the production wiring,
// at the same moment and again after. One order, one customer, one sale.
func TestWooOrderOnDemand_Integration_oneOrderOneCustomerOneSale(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	const secret = "on-demand-secret"
	skuID, warehouseID := seedProductSKUWarehouse(t, db, ctx)

	shop := &paidGuestOrder{order: integrationsDomain.WooOrder{
		ID: 912, Number: "CB-8101", OrderKey: "wc_order_x", Status: "processing", Currency: "EUR",
		Total: "20.00", DiscountTotal: "0.00", ShippingTotal: "0.00", TotalTax: "0.00",
		Billing:     integrationsDomain.WooAddress{FirstName: "Ana", LastName: "Guest", Email: "ana.guest@example.com"},
		DateCreated: "2026-12-30T10:00:00", DateModified: "2026-12-30T10:00:00",
		LineItems: []integrationsDomain.WooOrderLineItem{
			{ProductID: 12, SKU: "ITEST-SKU-1", Name: "Item", Quantity: 2, Price: "10", Subtotal: "20.00", Total: "20.00"},
		},
	}}
	sealed, err := crypto.Encrypt(secret, "cs")
	require.NoError(t, err)
	var connID string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		conn := &integrationsDomain.Connection{TenantID: tenant.IDFromContext(ctx), Provider: integrationsDomain.ProviderWooCommerce,
			StoreURL: "https://on-demand.example.com", ConsumerKey: "ck", ConsumerSecretEncrypted: sealed,
			Status: integrationsDomain.StatusConnected, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewConnectionRepo(db).Create(ctx, conn); err != nil {
			return err
		}
		connID = conn.ID
		if err := repositories.NewSyncScheduleRepo(db).Upsert(ctx, &channelsDomain.SyncSchedule{
			TenantID: conn.TenantID, ConnectionID: conn.ID, EntityType: channelsDomain.SyncEntityOrders,
			Direction: channelsDomain.SyncDirectionImport, Enabled: true, IntervalMinutes: 5,
			DefaultWarehouseID: &warehouseID, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		return repositories.NewStockMovementRepo(db).Create(ctx, &invDomain.StockMovement{TenantID: conn.TenantID,
			SKUID: skuID, WarehouseID: warehouseID, Type: invDomain.MovementTypeReceipt, QuantityDelta: 10, OccurredAt: now, CreatedAt: now})
	}))

	orders := integrations.NewWooOrderImport(db, repositories.NewOutboxRepository(db), shop, secret)
	onDemand := appchannels.NewImportMissingWooOrderUseCase(appchannels.ImportMissingWooOrderDeps{
		DB: db, Connections: repositories.NewConnectionRepo(db), Schedules: repositories.NewSyncScheduleRepo(db),
		Importer: orders, PerShop: letAll{}, PerOrder: letAll{}, Wait: 30 * time.Second,
	})
	scheduled := func() {
		_, err := orders.Execute(ctx, appchannels.ImportWooOrdersInput{ConnectionID: connID, DefaultWarehouseID: warehouseID})
		assert.NoError(t, err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); <-start; onDemand.Import(ctx, appchannels.MissingOrderRef{Number: "CB-8101"}) }()
		go func() { defer wg.Done(); <-start; scheduled() }()
	}
	close(start)
	wg.Wait()
	scheduled()
	assert.True(t, onDemand.Import(ctx, appchannels.MissingOrderRef{Number: "CB-8101", ExternalOrderID: "912"}), "here now")

	var origins, customers, sales int64
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		if err := tx.Raw(`SELECT COUNT(*) FROM sales_order_origins WHERE connection_id = ?`, connID).Scan(&origins).Error; err != nil {
			return err
		}
		if err := tx.Raw(`SELECT COUNT(*) FROM customers WHERE LOWER(email) = 'ana.guest@example.com'`).Scan(&customers).Error; err != nil {
			return err
		}
		return tx.Raw(`SELECT COUNT(*) FROM stock_movements WHERE sku_id = ? AND type = ?`, skuID, invDomain.MovementTypeSale).Scan(&sales).Error
	}))
	assert.Equal(t, int64(1), origins, "one order")
	assert.Equal(t, int64(1), customers, "one customer")
	assert.Equal(t, int64(1), sales, "one sale")
}
