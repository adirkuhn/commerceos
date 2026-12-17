package channels

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// skusByGTIN finds the SKUs carrying a barcode, as GTINs compare (ISP:
// the one method of pms.SKUDedupeStore this needs).
type skusByGTIN interface {
	SKUsByKeys(ctx context.Context, codes, gtins []string) ([]pmsDomain.StoredSKU, error)
}

// ProductRef names a product for a link to it.
type ProductRef struct {
	ProductID   string
	ProductName string
}

// BolOfferHolder is the other listing that holds the offer for an EAN.
type BolOfferHolder struct {
	ProductRef
	ListingID string
	OfferID   string
}

// BolOfferLink is how one sellable variant of a product stands with Bol:
// its EAN now, its listing (the offer it is linked to and the EAN that
// offer was made for), and what needs the user when the two disagree.
type BolOfferLink struct {
	VariantID *string // nil for a product without variants
	SKUCode   string
	// EAN is the EAN a push sends now: "" when the SKU has none, or none
	// Bol accepts (the push reports that itself).
	EAN     string
	State   channelsDomain.BolOfferLinkState
	Listing *channelsDomain.ProductChannelListing
	// HeldBy is set for BolOfferLinkedElsewhere.
	HeldBy *BolOfferHolder
	// OfferEANProducts are, for BolOfferEANChangedState, the other
	// products carrying the EAN the linked offer was made for -- where
	// that offer can move to.
	OfferEANProducts []ProductRef
	// LastPush is the listing's latest sync log entry, nil without one.
	LastPush *channelsDomain.SyncLogEntry
}

// BolOfferLinks reads a product's Bol offer links for the product page.
// Nothing here calls Bol: the offer's EAN is what the listing stored.
type BolOfferLinks struct {
	db               *gorm.DB
	productRepo      pmsDomain.ProductRepository
	variantRepo      pmsDomain.VariantRepository
	skuRepo          pmsDomain.SKURepository
	listingRepo      channelsDomain.ProductChannelListingRepository
	overrideRepo     channelsDomain.BolProductOverrideRepository
	variantOverrides channelsDomain.BolVariantOverrideRepository
	syncLogRepo      channelsDomain.SyncLogRepository
	skusByGTIN       skusByGTIN
}

func NewBolOfferLinks(
	db *gorm.DB,
	productRepo pmsDomain.ProductRepository,
	variantRepo pmsDomain.VariantRepository,
	skuRepo pmsDomain.SKURepository,
	listingRepo channelsDomain.ProductChannelListingRepository,
	overrideRepo channelsDomain.BolProductOverrideRepository,
	variantOverrides channelsDomain.BolVariantOverrideRepository,
	syncLogRepo channelsDomain.SyncLogRepository,
	skusByGTIN skusByGTIN,
) *BolOfferLinks {
	return &BolOfferLinks{
		db: db, productRepo: productRepo, variantRepo: variantRepo, skuRepo: skuRepo, listingRepo: listingRepo,
		overrideRepo: overrideRepo, variantOverrides: variantOverrides, syncLogRepo: syncLogRepo, skusByGTIN: skusByGTIN,
	}
}

// List answers one link per sellable variant (bulk pools and variants
// without exactly one SKU are left out, as a push leaves them out), in
// variant order. A few indexed reads per variant.
func (uc *BolOfferLinks) List(ctx context.Context, productID, connectionID string) ([]BolOfferLink, error) {
	var out []BolOfferLink
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		product, err := uc.productRepo.FindByID(ctx, productID)
		if err != nil {
			return err
		}
		variants, err := uc.variantRepo.ListByProduct(ctx, productID)
		if err != nil {
			return err
		}
		override, err := uc.overrideRepo.FindByProductAndConnection(ctx, productID, connectionID)
		if err != nil {
			return err
		}
		variantOverrides := map[string]*channelsDomain.BolVariantOverride{}
		if product.HasVariants {
			vos, err := uc.variantOverrides.ListByProductAndConnection(ctx, productID, connectionID)
			if err != nil {
				return err
			}
			for i := range vos {
				variantOverrides[vos[i].VariantID] = &vos[i]
			}
		}
		listings, err := uc.listingRepo.ListByProductAndConnection(ctx, productID, connectionID)
		if err != nil {
			return err
		}
		for _, v := range variants {
			skus, err := uc.skuRepo.ListByVariant(ctx, v.ID)
			if err != nil {
				return err
			}
			if len(skus) != 1 || skus[0].UnitType == pmsDomain.SKUUnitTypeKilo {
				continue
			}
			variantID := bolListingVariantID(*product, v.ID)
			vo := channelsDomain.BolOverrideForVariant(override, variantOverrides[v.ID], product.HasVariants)
			ean, _ := bolEAN(skus[0], vo)
			link := BolOfferLink{VariantID: variantID, SKUCode: skus[0].SKUCode, EAN: ean}
			link.Listing = listingForVariant(listings, variantID)
			if err := uc.fill(ctx, &link, productID, connectionID); err != nil {
				return err
			}
			out = append(out, link)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("bolOfferLinks.List: %w", err)
	}
	return out, nil
}

// fill works out the link's state and what the user needs to act on it.
func (uc *BolOfferLinks) fill(ctx context.Context, link *BolOfferLink, productID, connectionID string) error {
	var holder *channelsDomain.ProductChannelListing
	if link.Listing == nil && link.EAN != "" {
		h, err := uc.listingRepo.FindByExternalEAN(ctx, connectionID, link.EAN)
		switch {
		case err == nil:
			holder = h
		case !errors.Is(err, channelsDomain.ErrListingNotFound):
			return err
		}
	}
	link.State = channelsDomain.BolOfferLinkStateOf(link.Listing, link.EAN, holder)

	switch link.State {
	case channelsDomain.BolOfferLinkedElsewhere:
		ref, err := uc.productRef(ctx, holder.ProductID)
		if err != nil {
			return err
		}
		link.HeldBy = &BolOfferHolder{ProductRef: ref, ListingID: holder.ID, OfferID: holder.ExternalID}
	case channelsDomain.BolOfferEANChangedState:
		gtin := pmsDomain.GTINKey(link.Listing.ExternalEAN)
		if gtin != "" {
			skus, err := uc.skusByGTIN.SKUsByKeys(ctx, nil, []string{gtin})
			if err != nil {
				return err
			}
			seen := map[string]bool{productID: true}
			for _, s := range skus {
				if !seen[s.ProductID] {
					seen[s.ProductID] = true
					link.OfferEANProducts = append(link.OfferEANProducts, ProductRef{ProductID: s.ProductID, ProductName: s.ProductName})
				}
			}
		}
	}

	if link.Listing != nil {
		entries, err := uc.syncLogRepo.ListByListing(ctx, link.Listing.ID, 1)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			link.LastPush = &entries[0]
		}
	}
	return nil
}

func (uc *BolOfferLinks) productRef(ctx context.Context, productID string) (ProductRef, error) {
	p, err := uc.productRepo.FindByID(ctx, productID)
	if errors.Is(err, pmsDomain.ErrProductNotFound) {
		return ProductRef{ProductID: productID}, nil
	}
	if err != nil {
		return ProductRef{}, err
	}
	return ProductRef{ProductID: p.ID, ProductName: p.Name}, nil
}

// listingForVariant picks the listing of one variant (nil: the
// product-level row) from a product's listings.
func listingForVariant(listings []channelsDomain.ProductChannelListing, variantID *string) *channelsDomain.ProductChannelListing {
	for i := range listings {
		l := listings[i]
		if (l.VariantID == nil) == (variantID == nil) && (variantID == nil || *l.VariantID == *variantID) {
			return &l
		}
	}
	return nil
}
