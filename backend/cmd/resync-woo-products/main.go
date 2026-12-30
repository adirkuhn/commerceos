// Command resync-woo-products syncs every product listed on a WooCommerce
// connection once, one at a time, so a change to what a sync sends reaches
// the products already in the shop: since #388 a variant sent as its own
// product shows only its own images, and since #389 each product takes
// over the images the shop already has by file name, so later syncs send
// them by id. See docs/woocommerce-images.md. Safe
// to run more than once. Only WooCommerce is synced (no Bol pusher).
//
// Usage:
//
//	go run ./cmd/resync-woo-products -dry-run                 # count only, every WooCommerce connection
//	go run ./cmd/resync-woo-products                          # sync, every WooCommerce connection
//	go run ./cmd/resync-woo-products -connection-id=xyz       # just one connection
//	go run ./cmd/resync-woo-products -pause=2s                # wait longer between products
package main

import (
	"context"
	"flag"
	"log"
	"time"

	channelsapp "github.com/adirkuhn/commerceos/application/channels"
	invapp "github.com/adirkuhn/commerceos/application/inventory"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/infrastructure/woocommerce"
	"github.com/adirkuhn/commerceos/internal/config"
	"github.com/adirkuhn/commerceos/internal/db"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func main() {
	connectionID := flag.String("connection-id", "", "only this connection (default: every WooCommerce connection, every tenant)")
	dryRun := flag.Bool("dry-run", false, "count the products without syncing them")
	pause := flag.Duration("pause", time.Second, "wait between two products")
	flag.Parse()

	cfg := config.Load()
	db, err := db.Open(cfg.DBDsn, 5)
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}

	connRepo := repositories.NewConnectionRepo(db)
	wooFactory := woocommerce.NewFactory()
	productRepo := repositories.NewProductRepo(db)
	variantRepo := repositories.NewVariantRepo(db)
	skuRepo := repositories.NewSKURepo(db)
	listingRepo := repositories.NewProductChannelListingRepo(db)
	syncLogRepo := repositories.NewSyncLogRepo(db)
	mediaRepo := repositories.NewMediaRepo(db)
	outbox := repositories.NewOutboxRepository(db)
	stockLevelUC := invapp.NewGetSKUStockLevelUseCase(
		db, repositories.NewStockMovementRepo(db), repositories.NewBatchRepo(db), repositories.NewTenantSettingsRepo(db),
	)
	resolveCategoryLinkUC := channelsapp.NewResolveCategoryLinkUseCase(db, repositories.NewExternalCategoryLinkRepo(db), repositories.NewCategoryRepo(db), outbox)
	pushUC := channelsapp.NewPushProductToWooUseCase(
		db, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret,
		productRepo, variantRepo, skuRepo, listingRepo, syncLogRepo, stockLevelUC, mediaRepo, resolveCategoryLinkUC, outbox,
	).WithWooImages(repositories.NewWooImagesRepo()).WithWooCategories(repositories.NewWooCategoriesRepo())
	syncStockUC := channelsapp.NewSyncStockToChannelsUseCase(
		db, skuRepo, variantRepo, listingRepo, syncLogRepo, connRepo, wooFactory, stockLevelUC, cfg.IntegrationsEncryptionSecret, nil, outbox,
	)
	syncProductUC := channelsapp.NewSyncProductToChannelsUseCase(
		db, productRepo, variantRepo, skuRepo, listingRepo, syncLogRepo, connRepo, wooFactory, cfg.IntegrationsEncryptionSecret,
		pushUC, mediaRepo, resolveCategoryLinkUC, nil, nil, syncStockUC, stockLevelUC, outbox,
	).WithWooImages(repositories.NewWooImagesRepo()).WithWooCategories(repositories.NewWooCategoriesRepo())
	uc := channelsapp.NewResyncWooProductsUseCase(channelsapp.ResyncWooProductsDeps{
		DB: db, Listings: listingRepo, Products: syncProductUC, Pause: *pause,
	})

	// ListByTenant relies on RLS alone -- under bypass_rls it returns every
	// tenant's connections (same pattern as cmd/repair-unmanaged-woo-stock).
	adminCtx := tenant.WithSuperAdmin(context.Background())
	var conns []integrationsDomain.Connection
	err = tenant.WithTenant(adminCtx, db, func(ctx context.Context) error {
		var err error
		conns, err = connRepo.ListByTenant(ctx)
		return err
	})
	if err != nil {
		log.Fatalf("list connections: %v", err)
	}

	var ran int
	for _, conn := range conns {
		if conn.Provider != integrationsDomain.ProviderWooCommerce || (*connectionID != "" && conn.ID != *connectionID) {
			continue
		}
		ran++
		result, err := uc.Execute(tenant.AsTenant(adminCtx, conn.TenantID), channelsapp.ResyncWooProductsInput{ConnectionID: conn.ID, DryRun: *dryRun})
		if err != nil {
			log.Printf("connection %s (%s): %v", conn.ID, conn.StoreURL, err)
			continue
		}
		log.Printf("connection %s (%s): %d product(s), %d synced, %d error(s)", conn.ID, conn.StoreURL, result.Products, result.Synced, len(result.Errors))
		for _, e := range result.Errors {
			log.Printf("  error: %s", e)
		}
	}

	if ran == 0 {
		if *connectionID != "" {
			log.Fatalf("no WooCommerce connection found with id %q", *connectionID)
		}
		log.Println("no WooCommerce connections found")
	}
	if *dryRun {
		log.Println("dry run: nothing synced")
	}
}
