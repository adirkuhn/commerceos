package channels

import (
	"context"
	"errors"
	"fmt"
	"log"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// BolRefusedOffer is the old offer of one refused push
// (channels.bol_offer.push_refused): its listing, and the refusal the
// listing showed when it was raised.
type BolRefusedOffer struct {
	ListingID, ConnectionID, OfferID, Reason string
}

// ZeroRefusedBolOfferStockUseCase sets the old Bol offer of a refused
// push to stock 0, so it stops selling stock that may no longer be true
// while the product's EAN is not the offer's (GitHub issue 178). It uses
// the same stock-only Bol call as unlinking an offer with zero stock.
//
// It is undone by normal sync, not by itself: once the EAN is fixed and a
// push succeeds, or the shop moves or replaces the offer, the push sends
// the real stock again. A refusal that was already resolved when this runs
// (the listing pushed fine since, has another offer or error, or is gone)
// leaves the offer alone.
//
// Bol does not show a stock change at once, so the stock is not read back.
type ZeroRefusedBolOfferStockUseCase struct {
	db          *gorm.DB
	listingRepo channelsDomain.ProductChannelListingRepository
	clients     bolClientSource
	outbox      eventrecord.Enqueuer
}

func NewZeroRefusedBolOfferStockUseCase(db *gorm.DB, listingRepo channelsDomain.ProductChannelListingRepository,
	clients bolClientSource, outbox eventrecord.Enqueuer) *ZeroRefusedBolOfferStockUseCase {
	return &ZeroRefusedBolOfferStockUseCase{db: db, listingRepo: listingRepo, clients: clients, outbox: outbox}
}

// Execute reports whether the offer was set to 0 (false, nil: the refusal
// was resolved already). An error is for retrying.
func (uc *ZeroRefusedBolOfferStockUseCase) Execute(ctx context.Context, in BolRefusedOffer) (bool, error) {
	var listing channelsDomain.ProductChannelListing
	found := false
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		l, err := uc.listingRepo.FindByID(ctx, in.ListingID)
		if errors.Is(err, channelsDomain.ErrListingNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		listing, found = *l, true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("zeroRefusedBolOfferStock: %w", err)
	}
	if !found || listing.ExternalID != in.OfferID || listing.SyncStatus != channelsDomain.SyncStatusError || listing.LastSyncError != in.Reason {
		return false, nil
	}

	client, err := uc.clients.ClientFor(ctx, listing.ConnectionID)
	if err != nil {
		return false, fmt.Errorf("zeroRefusedBolOfferStock: %w", err)
	}
	// The stock before is only for the record: not knowing it does not
	// keep the offer on sale.
	var before any
	if offer, err := client.GetOffer(ctx, in.OfferID); err == nil {
		before = offer.StockAmount
	} else {
		log.Printf("zeroRefusedBolOfferStock: read stock of offer %s: %v", in.OfferID, err)
	}
	if err := client.SetOfferStock(ctx, in.OfferID, 0); err != nil {
		return false, fmt.Errorf("zeroRefusedBolOfferStock: set offer %s stock to 0: %w", in.OfferID, err)
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		return eventrecord.Record(ctx, uc.outbox, events.BolOfferStockZeroed, listing.ID,
			eventrecord.Data{"product_id": listing.ProductID, "connection_id": listing.ConnectionID,
				"offer_id": listing.ExternalID, "offer_ean": listing.ExternalEAN, "reason": in.Reason},
			eventrecord.NewChanges().Set("stock", before, 0))
	})
	if err != nil {
		return false, fmt.Errorf("zeroRefusedBolOfferStock: %w", err)
	}
	return true, nil
}
