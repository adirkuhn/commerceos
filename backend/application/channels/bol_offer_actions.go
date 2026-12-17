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
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Why a Bol listing was removed by a user action -- data.reason of
// channels.product_listing.deleted.
const (
	ListingDeletedReasonUnlinked = "unlinked"
	// ListingDeletedReasonNewOffer: the product's EAN changed and it gets
	// a new offer for its new EAN.
	ListingDeletedReasonNewOffer = "new_offer"
)

// BolOfferActions lets the user fix a product's Bol offer links from the
// product page, without database access: unlink an offer, give a product
// whose EAN changed a new offer, move an offer to the product carrying its
// EAN, link an existing offer, and look offers up on Bol.
//
// A Bol offer belongs to one EAN for good, so every link is checked
// against the EAN of the variant it belongs to. After a change the product
// is pushed (Bol's offer API answers synchronously, so the push result is
// Bol's); a failing push does not undo the change, it is returned as
// BolOfferActionResult.PushError and recorded in the sync log like any
// push.
type BolOfferActions struct {
	db          *gorm.DB
	connRepo    integrationsDomain.ConnectionRepository
	bolFactory  integrationsDomain.BolClientFactory
	encSecret   string
	productRepo pmsDomain.ProductRepository
	eans        bolEANReader
	listingRepo channelsDomain.ProductChannelListingRepository
	outbox      eventrecord.Enqueuer
	pusher      bolProductPusher
}

func NewBolOfferActions(
	db *gorm.DB,
	connRepo integrationsDomain.ConnectionRepository,
	bolFactory integrationsDomain.BolClientFactory,
	encryptionSecret string,
	productRepo pmsDomain.ProductRepository,
	variantRepo pmsDomain.VariantRepository,
	skuRepo pmsDomain.SKURepository,
	listingRepo channelsDomain.ProductChannelListingRepository,
	overrideRepo channelsDomain.BolProductOverrideRepository,
	variantOverrides channelsDomain.BolVariantOverrideRepository,
	outbox eventrecord.Enqueuer,
	pusher bolProductPusher,
) *BolOfferActions {
	return &BolOfferActions{
		db: db, connRepo: connRepo, bolFactory: bolFactory, encSecret: encryptionSecret,
		productRepo: productRepo, listingRepo: listingRepo, outbox: outbox, pusher: pusher,
		eans: bolEANReader{productRepo: productRepo, variantRepo: variantRepo, skuRepo: skuRepo, overrideRepo: overrideRepo, variantOverrides: variantOverrides},
	}
}

// BolOfferActionResult reports the push that followed an action.
type BolOfferActionResult struct {
	PushError error
}

type UnlinkBolOfferInput struct {
	ConnectionID, ListingID string
	OnBol                   channelsDomain.BolOfferRemoval
}

// Unlink removes the listing and does OnBol to its offer on Bol first (a
// failure there leaves the link as it was). The product is not pushed: a
// next push links the offer Bol has for its EAN again (or creates one) as
// long as the product stays in the Bol channel.
func (uc *BolOfferActions) Unlink(ctx context.Context, in UnlinkBolOfferInput) error {
	if err := uc.unlink(ctx, in.ConnectionID, in.ListingID, in.OnBol, ListingDeletedReasonUnlinked); err != nil {
		return fmt.Errorf("bolOfferActions.Unlink: %w", err)
	}
	return nil
}

type NewBolOfferInput struct {
	ConnectionID, ListingID string
	// OldOffer is what happens to the offer the listing has now.
	OldOffer channelsDomain.BolOfferRemoval
}

// NewOffer is only for a listing whose product's EAN changed (else
// ErrBolOfferEANNotChanged): it lets go of the listing's offer (stock 0 by default, or deleted,
// or kept) and pushes the product, which links Bol's offer for the
// product's EAN now or creates one, storing its id and EAN.
func (uc *BolOfferActions) NewOffer(ctx context.Context, in NewBolOfferInput) (BolOfferActionResult, error) {
	listing, err := uc.listing(ctx, in.ConnectionID, in.ListingID)
	if err != nil {
		return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.NewOffer: %w", err)
	}
	if err := uc.eanChanged(ctx, listing); err != nil {
		return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.NewOffer: %w", err)
	}
	if err := uc.unlink(ctx, in.ConnectionID, in.ListingID, in.OldOffer, ListingDeletedReasonNewOffer); err != nil {
		return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.NewOffer: %w", err)
	}
	return BolOfferActionResult{PushError: uc.push(ctx, listing.ProductID, in.ConnectionID)}, nil
}

type MoveBolOfferInput struct {
	ConnectionID, ListingID string
	// ProductID is the product the offer moves to: one of its variants
	// must carry the offer's EAN and have no Bol offer of its own.
	ProductID string
}

// Move hands the listing's offer to the product carrying the offer's EAN
// (what fixed a product whose barcode was changed to another article's),
// then pushes that product -- its own stock goes to the offer -- and the
// product the offer came from, which then gets the offer for its own EAN.
func (uc *BolOfferActions) Move(ctx context.Context, in MoveBolOfferInput) (BolOfferActionResult, error) {
	listing, err := uc.listing(ctx, in.ConnectionID, in.ListingID)
	if err != nil {
		return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.Move: %w", err)
	}
	offerEAN := listing.ExternalEAN
	if offerEAN == "" {
		client, err := uc.client(ctx, in.ConnectionID)
		if err != nil {
			return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.Move: %w", err)
		}
		offer, err := client.GetOffer(ctx, listing.ExternalID)
		if err != nil {
			return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.Move: %w", bolFailed(err))
		}
		offerEAN = offer.EAN
	}
	from := listing.ProductID
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		variantID, err := uc.freeVariantWithEAN(ctx, in.ProductID, in.ConnectionID, offerEAN)
		if err != nil {
			return err
		}
		current, err := uc.listingRepo.FindByID(ctx, listing.ID)
		if err != nil {
			return err
		}
		before := *current
		current.ProductID = in.ProductID
		current.VariantID = variantID
		current.ExternalEAN = offerEAN
		current.SyncStatus = channelsDomain.SyncStatusPending
		current.LastSyncError = ""
		current.NotForSaleNote = ""
		if err := uc.listingRepo.Update(ctx, current); err != nil {
			return err
		}
		return recordListingUpdated(ctx, uc.outbox, before, *current)
	})
	if err != nil {
		return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.Move: %w", err)
	}
	result := BolOfferActionResult{PushError: uc.push(ctx, in.ProductID, in.ConnectionID)}
	if from != in.ProductID {
		if err := uc.push(ctx, from, in.ConnectionID); err != nil {
			log.Printf("bolOfferActions.Move: push product %s the offer left: %v", from, err)
		}
	}
	return result, nil
}

type LinkBolOfferInput struct {
	ConnectionID, ProductID string
	VariantID               *string // nil for a product without variants
	OfferID                 string
}

// Link links an offer that exists on Bol to a variant without an offer,
// after checking on Bol that the offer was made for the variant's EAN and
// here that no other listing holds it, then pushes the product.
func (uc *BolOfferActions) Link(ctx context.Context, in LinkBolOfferInput) (BolOfferActionResult, error) {
	client, err := uc.client(ctx, in.ConnectionID)
	if err != nil {
		return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.Link: %w", err)
	}
	offer, err := client.GetOffer(ctx, in.OfferID)
	if err != nil {
		return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.Link: %w", bolFailed(err))
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		product, variants, err := uc.eans.read(ctx, in.ProductID, in.ConnectionID)
		if err != nil {
			return err
		}
		v, ok := variantNamed(variants, product, in.VariantID)
		if !ok {
			return pmsDomain.ErrVariantNotFound
		}
		if v.EAN == "" || v.EAN != offer.EAN {
			return fmt.Errorf("%w: the offer is for %s, the product has %s", channelsDomain.ErrBolOfferEANMismatch, offer.EAN, v.EAN)
		}
		if err := uc.offerFree(ctx, in.ConnectionID, in.OfferID); err != nil {
			return err
		}
		if _, err := uc.listingRepo.FindByProductVariantAndConnection(ctx, in.ProductID, v.VariantID, in.ConnectionID); err == nil {
			return channelsDomain.ErrProductAlreadyLinkedToConnection
		} else if !errors.Is(err, channelsDomain.ErrListingNotFound) {
			return err
		}
		l := channelsDomain.ProductChannelListing{
			TenantID: tenant.IDFromContext(ctx), ProductID: in.ProductID, ConnectionID: in.ConnectionID,
			Provider: string(integrationsDomain.ProviderBol), ExternalID: in.OfferID, ExternalEAN: offer.EAN,
			VariantID: v.VariantID, SyncStatus: channelsDomain.SyncStatusPending,
		}
		if err := uc.listingRepo.Create(ctx, &l); err != nil {
			return err
		}
		return recordListingCreated(ctx, uc.outbox, l, ListingSourceLinkExisting)
	})
	if err != nil {
		return BolOfferActionResult{}, fmt.Errorf("bolOfferActions.Link: %w", err)
	}
	return BolOfferActionResult{PushError: uc.push(ctx, in.ProductID, in.ConnectionID)}, nil
}

// BolOfferMatch is an offer found on Bol, with the product it is linked
// to here, if any.
type BolOfferMatch struct {
	Offer    integrationsDomain.BolOffer
	LinkedTo *BolOfferHolder
}

// Search looks offers up on Bol by EAN, or else by reference.
func (uc *BolOfferActions) Search(ctx context.Context, connectionID string, filter integrationsDomain.BolOfferFilter) ([]BolOfferMatch, error) {
	if filter.EAN == "" && filter.Reference == "" {
		return nil, nil
	}
	if filter.EAN != "" {
		if ean, ok := pmsDomain.ToGTIN13(filter.EAN); ok {
			filter.EAN = ean
		}
	}
	client, err := uc.client(ctx, connectionID)
	if err != nil {
		return nil, fmt.Errorf("bolOfferActions.Search: %w", err)
	}
	offers, err := client.ListOffers(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("bolOfferActions.Search: %w", bolFailed(err))
	}
	out := make([]BolOfferMatch, len(offers))
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		for i, o := range offers {
			out[i] = BolOfferMatch{Offer: o}
			l, err := uc.listingRepo.FindByExternalID(ctx, connectionID, o.OfferID)
			if errors.Is(err, channelsDomain.ErrListingNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			ref, err := uc.productRef(ctx, l.ProductID)
			if err != nil {
				return err
			}
			out[i].LinkedTo = &BolOfferHolder{ProductRef: ref, ListingID: l.ID, OfferID: l.ExternalID}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("bolOfferActions.Search: %w", err)
	}
	return out, nil
}

// Offer reads the listing's offer as Bol has it now (its EAN, stock and
// prices on Bol).
func (uc *BolOfferActions) Offer(ctx context.Context, connectionID, listingID string) (integrationsDomain.BolOffer, error) {
	listing, err := uc.listing(ctx, connectionID, listingID)
	if err != nil {
		return integrationsDomain.BolOffer{}, fmt.Errorf("bolOfferActions.Offer: %w", err)
	}
	client, err := uc.client(ctx, connectionID)
	if err != nil {
		return integrationsDomain.BolOffer{}, fmt.Errorf("bolOfferActions.Offer: %w", err)
	}
	offer, err := client.GetOffer(ctx, listing.ExternalID)
	if err != nil {
		return integrationsDomain.BolOffer{}, fmt.Errorf("bolOfferActions.Offer: %w", bolFailed(err))
	}
	return offer, nil
}

// unlink does removal to the listing's offer on Bol, then deletes the
// listing.
func (uc *BolOfferActions) unlink(ctx context.Context, connectionID, listingID string, removal channelsDomain.BolOfferRemoval, reason string) error {
	removal, err := channelsDomain.ParseBolOfferRemoval(string(removal))
	if err != nil {
		return err
	}
	listing, err := uc.listing(ctx, connectionID, listingID)
	if err != nil {
		return err
	}
	if removal != channelsDomain.BolOfferKeep {
		client, err := uc.client(ctx, connectionID)
		if err != nil {
			return err
		}
		if removal == channelsDomain.BolOfferDelete {
			err = client.DeleteOffer(ctx, listing.ExternalID)
		} else {
			err = client.SetOfferStock(ctx, listing.ExternalID, 0)
		}
		if err != nil {
			return bolFailed(err)
		}
	}
	return tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		if err := uc.listingRepo.Delete(ctx, listing.ID); err != nil {
			return err
		}
		data := listingData(listing)
		data["reason"] = reason
		data["on_bol"] = string(removal)
		return eventrecord.Record(ctx, uc.outbox, events.ProductListingDeleted, listing.ID, data)
	})
}

// eanChanged fails with ErrBolOfferEANNotChanged unless the EAN of the
// listing's variant is no longer the one its offer was made for (asked
// from Bol when not known yet).
func (uc *BolOfferActions) eanChanged(ctx context.Context, listing channelsDomain.ProductChannelListing) error {
	var current string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		product, variants, err := uc.eans.read(ctx, listing.ProductID, listing.ConnectionID)
		if err != nil {
			return err
		}
		if v, ok := variantNamed(variants, product, listing.VariantID); ok {
			current = v.EAN
		}
		return nil
	})
	if err != nil {
		return err
	}
	offerEAN := listing.ExternalEAN
	if offerEAN == "" {
		client, err := uc.client(ctx, listing.ConnectionID)
		if err != nil {
			return err
		}
		offer, err := client.GetOffer(ctx, listing.ExternalID)
		if err != nil {
			return bolFailed(err)
		}
		offerEAN = offer.EAN
	}
	if offerEAN == current {
		return channelsDomain.ErrBolOfferEANNotChanged
	}
	return nil
}

// listing reads a Bol listing of the connection.
func (uc *BolOfferActions) listing(ctx context.Context, connectionID, listingID string) (channelsDomain.ProductChannelListing, error) {
	var out channelsDomain.ProductChannelListing
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		l, err := uc.listingRepo.FindByID(ctx, listingID)
		if err != nil {
			return err
		}
		if l.ConnectionID != connectionID {
			return channelsDomain.ErrListingNotFound
		}
		if l.Provider != string(integrationsDomain.ProviderBol) {
			return channelsDomain.ErrListingNotBol
		}
		out = *l
		return nil
	})
	return out, err
}

// freeVariantWithEAN is the variant of productID that carries ean and has
// no Bol listing on the connection yet.
func (uc *BolOfferActions) freeVariantWithEAN(ctx context.Context, productID, connectionID, ean string) (*string, error) {
	_, variants, err := uc.eans.read(ctx, productID, connectionID)
	if err != nil {
		return nil, err
	}
	var eans []string
	for _, v := range variants {
		if v.EAN == "" || v.EAN != ean {
			eans = append(eans, v.EAN)
			continue
		}
		if _, err := uc.listingRepo.FindByProductVariantAndConnection(ctx, productID, v.VariantID, connectionID); err == nil {
			return nil, channelsDomain.ErrProductAlreadyLinkedToConnection
		} else if !errors.Is(err, channelsDomain.ErrListingNotFound) {
			return nil, err
		}
		return v.VariantID, nil
	}
	return nil, fmt.Errorf("%w: the offer is for %s, the product has %v", channelsDomain.ErrBolOfferEANMismatch, ean, eans)
}

// offerFree fails when a listing of the connection already holds offerID.
func (uc *BolOfferActions) offerFree(ctx context.Context, connectionID, offerID string) error {
	holder, err := uc.listingRepo.FindByExternalID(ctx, connectionID, offerID)
	if errors.Is(err, channelsDomain.ErrListingNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	ref, err := uc.productRef(ctx, holder.ProductID)
	if err != nil {
		return err
	}
	name := ref.ProductName
	if name == "" {
		name = ref.ProductID
	}
	return fmt.Errorf("%w: %s", channelsDomain.ErrBolOfferLinkedElsewhere, name)
}

func (uc *BolOfferActions) productRef(ctx context.Context, productID string) (ProductRef, error) {
	p, err := uc.productRepo.FindByID(ctx, productID)
	if errors.Is(err, pmsDomain.ErrProductNotFound) {
		return ProductRef{ProductID: productID}, nil
	}
	if err != nil {
		return ProductRef{}, err
	}
	return ProductRef{ProductID: p.ID, ProductName: p.Name}, nil
}

func (uc *BolOfferActions) push(ctx context.Context, productID, connectionID string) error {
	if uc.pusher == nil {
		return nil
	}
	_, err := uc.pusher.Execute(ctx, PushProductToBolInput{ProductID: productID, ConnectionID: connectionID})
	return err
}

func (uc *BolOfferActions) client(ctx context.Context, connectionID string) (integrationsDomain.BolClient, error) {
	var conn integrationsDomain.Connection
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		c, err := uc.connRepo.FindByID(ctx, connectionID)
		if err != nil {
			return err
		}
		conn = *c
		return nil
	})
	if err != nil {
		return nil, err
	}
	if conn.Provider != integrationsDomain.ProviderBol {
		return nil, channelsDomain.ErrListingNotBol
	}
	secret, err := crypto.Decrypt(uc.encSecret, conn.ConsumerSecretEncrypted)
	if err != nil {
		return nil, fmt.Errorf("decrypt secret: %w", err)
	}
	return uc.bolFactory.NewClient(conn.ConsumerKey, secret)
}

// variantNamed picks the variant variantID names (nil: the product's only
// variant, for a product without variants).
func variantNamed(variants []bolVariantEAN, product *pmsDomain.Product, variantID *string) (bolVariantEAN, bool) {
	for _, v := range variants {
		if variantID == nil && v.VariantID == nil {
			return v, true
		}
		if variantID != nil && v.VariantID != nil && *v.VariantID == *variantID {
			return v, true
		}
	}
	if variantID == nil && !product.HasVariants && len(variants) == 1 {
		return variants[0], true
	}
	return bolVariantEAN{}, false
}

// bolFailed marks an error of a Bol call, keeping Bol's reason as detail.
func bolFailed(err error) error {
	return fmt.Errorf("%w: %w", channelsDomain.ErrBolOfferRequestFailed, err)
}
