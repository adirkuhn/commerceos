package channels

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// connectionListingLister lists a connection's listing rows.
type connectionListingLister interface {
	ListByConnection(ctx context.Context, connectionID string) ([]channelsDomain.ProductChannelListing, error)
}

// productSyncer syncs one product to every channel it is listed on
// (SyncProductToChannelsUseCase).
type productSyncer interface {
	Execute(ctx context.Context, productID string) error
}

// ResyncWooProductsDeps is what ResyncWooProductsUseCase needs.
type ResyncWooProductsDeps struct {
	DB       *gorm.DB
	Listings connectionListingLister
	Products productSyncer
	// Pause is the wait between two products, so the shop is not flooded.
	Pause time.Duration
	// Sleep waits; time.Sleep when nil.
	Sleep func(time.Duration)
}

// ResyncWooProductsInput names the connection; DryRun only counts.
type ResyncWooProductsInput struct {
	ConnectionID string
	DryRun       bool
}

// ResyncWooProductsResult is what one run did.
type ResyncWooProductsResult struct {
	Products int
	Synced   int
	Errors   []string
}

// ResyncWooProductsUseCase syncs every product listed on a WooCommerce
// connection once, one at a time, so a change to what a sync sends
// reaches the products already in the shop (#388's images per variant).
// Safe to run more than once.
type ResyncWooProductsUseCase struct{ d ResyncWooProductsDeps }

func NewResyncWooProductsUseCase(d ResyncWooProductsDeps) *ResyncWooProductsUseCase {
	if d.Sleep == nil {
		d.Sleep = time.Sleep
	}
	return &ResyncWooProductsUseCase{d: d}
}

// Execute runs in the caller's tenant.
func (uc *ResyncWooProductsUseCase) Execute(ctx context.Context, in ResyncWooProductsInput) (*ResyncWooProductsResult, error) {
	var listings []channelsDomain.ProductChannelListing
	err := tenant.WithTenant(ctx, uc.d.DB, func(ctx context.Context) error {
		var err error
		listings, err = uc.d.Listings.ListByConnection(ctx, in.ConnectionID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("resyncWooProducts: %w", err)
	}
	products := distinctProducts(listings)
	out := &ResyncWooProductsResult{Products: len(products)}
	if in.DryRun {
		return out, nil
	}
	for i, id := range products {
		if i > 0 {
			uc.d.Sleep(uc.d.Pause)
		}
		if err := uc.d.Products.Execute(ctx, id); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		out.Synced++
	}
	return out, nil
}

// distinctProducts is the listings' products, each once, in order.
func distinctProducts(listings []channelsDomain.ProductChannelListing) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range listings {
		if !seen[l.ProductID] {
			seen[l.ProductID] = true
			out = append(out, l.ProductID)
		}
	}
	return out
}
