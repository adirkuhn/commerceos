package channels

import (
	"context"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// recheckBolForSaleLimit bounds one run: only offers created in the last
// minutes are due.
const recheckBolForSaleLimit = 200

// recheckBolForSaleGiveUp is how long a recheck Bol keeps failing is
// retried; after that it is dropped and the next push checks the offer.
const recheckBolForSaleGiveUp = 24 * time.Hour

// RecheckBolForSaleUseCase is the recheck_bol_for_sale global job: for
// every listing whose new offer's for-sale answer was put off (see
// ProductChannelListing.ForSaleRecheckAt), any tenant, ask Bol now and
// store its not-for-sale note, notifying when the offer is not for sale.
// One failed lookup is logged and retried next run; only failing to list
// the due rechecks fails the run.
type RecheckBolForSaleUseCase struct {
	db          *gorm.DB
	listingRepo channelsDomain.ProductChannelListingRepository
	productRepo pmsDomain.ProductRepository
	clients     bolClientSource
	notifier    notifier
	outbox      eventrecord.Enqueuer
	now         func() time.Time
}

func NewRecheckBolForSaleUseCase(
	db *gorm.DB,
	listingRepo channelsDomain.ProductChannelListingRepository,
	productRepo pmsDomain.ProductRepository,
	clients bolClientSource,
	notifier notifier,
	outbox eventrecord.Enqueuer,
	now func() time.Time,
) *RecheckBolForSaleUseCase {
	return &RecheckBolForSaleUseCase{db: db, listingRepo: listingRepo, productRepo: productRepo, clients: clients, notifier: notifier, outbox: outbox, now: now}
}

func (uc *RecheckBolForSaleUseCase) Run(ctx context.Context) error {
	adminCtx := tenant.WithSuperAdmin(ctx)
	now := uc.now()

	var due []channelsDomain.ProductChannelListing
	err := tenant.WithTenant(adminCtx, uc.db, func(ctx context.Context) error {
		var err error
		due, err = uc.listingRepo.ListForSaleRechecksDue(ctx, now, recheckBolForSaleLimit)
		return err
	})
	if err != nil {
		return fmt.Errorf("recheckBolForSale: %w", err)
	}

	clients := map[string]integrationsDomain.BolClient{}
	for _, l := range due {
		tenantCtx := tenant.WithTenantID(adminCtx, l.TenantID)
		client, ok := clients[l.ConnectionID]
		if !ok {
			if client, err = uc.clients.ClientFor(tenantCtx, l.ConnectionID); err != nil {
				log.Printf("recheckBolForSale: listing %s: %v", l.ID, err)
				continue
			}
			clients[l.ConnectionID] = client
		}
		if err := uc.recheck(tenantCtx, client, l, now); err != nil {
			log.Printf("recheckBolForSale: listing %s: %v", l.ID, err)
		}
	}
	return nil
}

func (uc *RecheckBolForSaleUseCase) recheck(ctx context.Context, client integrationsDomain.BolClient, l channelsDomain.ProductChannelListing, now time.Time) error {
	note, checkErr := bolNotForSaleNote(ctx, client, l.ExternalID)
	if checkErr != nil && now.Sub(*l.ForSaleRecheckAt) < recheckBolForSaleGiveUp {
		return checkErr
	}
	var productName string
	var noteChanged bool
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		// Read again: a push since the listing was listed may have
		// checked the offer already.
		current, err := uc.listingRepo.FindByID(ctx, l.ID)
		if err != nil {
			return err
		}
		if current.ForSaleRecheckAt == nil {
			return nil
		}
		before := *current
		current.ForSaleRecheckAt = nil
		if checkErr == nil {
			current.NotForSaleNote = note
		}
		current.UpdatedAt = now
		if err := uc.listingRepo.Update(ctx, current); err != nil {
			return err
		}
		noteChanged = current.NotForSaleNote != before.NotForSaleNote
		if !noteChanged {
			return nil
		}
		if p, err := uc.productRepo.FindByID(ctx, current.ProductID); err == nil {
			productName = p.Name
		}
		return recordListingUpdated(ctx, uc.outbox, before, *current)
	})
	if err != nil {
		return err
	}
	if checkErr != nil {
		return fmt.Errorf("gave up asking Bol: %w", checkErr)
	}
	if noteChanged && note != "" {
		if _, err := uc.notifier.Execute(ctx, notForSaleNotification(l.ProductID, productName, note)); err != nil {
			log.Printf("recheckBolForSale: notify for product %s: %v", l.ProductID, err)
		}
	}
	return nil
}
