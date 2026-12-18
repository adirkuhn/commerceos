package channels

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	notificationsDomain "github.com/adirkuhn/commerceos/domain/notifications"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func (uc *PushProductToBolUseCase) pushOne(
	ctx context.Context, client integrationsDomain.BolClient, product pmsDomain.Product, pu variantPush,
	override *channelsDomain.BolProductOverride, content *channelsDomain.BolProductContent, existing channelsDomain.ProductChannelListing,
	connectionID, economicOperatorID, condition, fulfilment, deliveryCode, gpcCode, reference string,
	priceIn channelsDomain.BolPriceInputs,
) (channelsDomain.ProductChannelListing, error) {
	// fail records this attempt as a failure in Sync History before
	// returning the error -- without this, a push failure (e.g. Bol
	// rejecting the offer payload) was a Go error the caller saw in logs
	// but the UI had zero record of, since recordSyncLog used to only ever
	// be called on the success paths below. existing may have no ID yet
	// (the very first push for this product/channel never got as far as
	// creating a listing) -- recordSyncLog treats an empty listing.ID as
	// "no listing to link this entry to" rather than erroring.
	fail := func(err error, fields map[string]string) (channelsDomain.ProductChannelListing, error) {
		uc.recordFailure(ctx, product, pu, existing, connectionID, err, fields)
		return channelsDomain.ProductChannelListing{}, err
	}

	ean, err := bolEAN(pu.SKU, override)
	if err != nil {
		return fail(fmt.Errorf("pushProductToBol: %w", err), nil)
	}

	// A Bol offer belongs to one EAN for good: Bol's offer update has no
	// EAN, so pushing a product whose EAN changed to its old offer would
	// put this product's stock and price on another article, and still
	// answer success. A listing made before the offer's EAN was stored
	// learns it from Bol here, once.
	original := existing
	if existing.ExternalID != "" {
		if existing.ExternalEAN == "" {
			offer, err := client.GetOffer(ctx, existing.ExternalID)
			if err != nil {
				return fail(fmt.Errorf("pushProductToBol: read offer: %w", err), nil)
			}
			existing.ExternalEAN = offer.EAN
		}
		if existing.BolOfferEANChanged(ean) {
			return uc.refuseEANChange(ctx, product, pu, original, existing, connectionID, ean)
		}
	}

	// title wins over product.Name when the merchant set a Bol-only name
	// override (Bol tab) -- feeds only the Title submitted to Bol's Product
	// Content API below, nothing else reads it, so this never touches Woo
	// or any other channel's copy of the product name.
	title := product.Name
	if override != nil && override.NameOverride != nil && *override.NameOverride != "" {
		title = *override.NameOverride
	}

	stockAmount := 0
	if uc.stockLevel != nil {
		if level, err := uc.stockLevel.Execute(ctx, pu.SKU.ID); err == nil && level != nil {
			stockAmount = int(level.Syncable)
		}
	}

	// Unless the merchant typed a price, each level leaves what the
	// webshop leaves at the regular price (see channels.ResolveBolPrices).
	prices, err := resolveBolPrices(ctx, client, ean, priceIn, bolPricingConfigOf(override))
	if err != nil {
		return fail(fmt.Errorf("pushProductToBol: price offer: %w", err), nil)
	}

	offerIn := integrationsDomain.BolOfferInput{
		EAN: ean, EconomicOperatorID: economicOperatorID, Reference: reference,
		ConditionCategory: condition, FulfilmentMethod: fulfilment, DeliveryCode: deliveryCode,
		Prices:      toBolOfferPrices(prices),
		StockAmount: stockAmount, StockManagedByRetailer: true,
	}

	offerFields := bolOfferToFields(offerIn)

	// No local listing yet doesn't mean no Bol offer exists yet -- it may
	// predate this integration, or a local listing row was lost while the
	// real offer survived. Blindly POSTing in that case 409 Conflicts
	// against the existing offer; checking first lets this link and update
	// it instead, same as if the local listing row had never gone missing.
	// An offer already linked to another listing is not linked a second
	// time (one offer feeds one listing): that is a conflict the user
	// resolves, shown on this product.
	if existing.ExternalID == "" {
		foundID, found, err := client.FindOfferByEAN(ctx, ean)
		if err != nil {
			return fail(fmt.Errorf("pushProductToBol: find offer by ean: %w", err), offerFields)
		}
		if found {
			holderName, held, err := uc.offerHolder(ctx, connectionID, foundID, ean)
			if err != nil {
				return fail(fmt.Errorf("pushProductToBol: find listing of offer: %w", err), offerFields)
			}
			if held {
				return fail(fmt.Errorf("pushProductToBol: %w: %s", channelsDomain.ErrBolOfferLinkedElsewhere, holderName), offerFields)
			}
			existing.ExternalID = foundID
		}
	}

	// Product content (manufacturer info, ingredients, etc -- the Bol tab's
	// "Product content" section) is submitted whenever the merchant has
	// filled any of it in, unconditionally -- not just on the unknown-EAN
	// create-retry path below. That path only ever fires for a genuinely
	// new offer; a product whose offer already exists takes the update
	// branch and would otherwise never submit content at all, no matter
	// how many fields were saved on the Bol tab. Content and the offer are
	// separate Bol resources (Product Content API vs Offers API), so this
	// keeps them in sync on every push regardless of offer create/update.
	contentAttrs, contentUnits := bolProductContentAttributes(content)
	// Internal Reference and Product Classification are two of Bol's
	// enrichmentLevel-0 (mandatory-for-sale) content attributes that were
	// never sent at all -- confirmed 2026-08-25 against Bol's real data
	// model (chunks[].attributes filtered to enrichmentLevel 0, sampled
	// across several categories: EAN, Internal Reference, Manufacturer
	// Name/Address/Email, Name, Product Classification is the stable
	// core set). Internal Reference is the offer's own reference/SKU code
	// (already computed above as `reference`); Product Classification is
	// a free-text category label (e.g. "Blush") -- this is what the
	// override's GPC Code field actually maps onto (the numeric GPC/chunk
	// id itself, gpc.chunkId, is a read-only classification Bol assigns,
	// not something this endpoint accepts). Both merge into contentAttrs
	// unconditionally (independent of whether the merchant filled in the
	// optional Bol tab content fields) since they're mandatory whenever
	// known.
	if reference != "" {
		if contentAttrs == nil {
			contentAttrs = map[string]string{}
		}
		contentAttrs["Internal Reference"] = reference
	}
	if gpcCode != "" {
		if contentAttrs == nil {
			contentAttrs = map[string]string{}
		}
		contentAttrs["Product Classification"] = gpcCode
	}
	contentSubmitted := false
	if len(contentAttrs) > 0 {
		if contentErr := client.SubmitProductContent(ctx, integrationsDomain.BolProductContentInput{
			EAN: ean, Title: title, Description: product.Description,
			Attributes: contentAttrs, AttributeUnits: contentUnits,
		}); contentErr != nil {
			return fail(fmt.Errorf("pushProductToBol: submit product content: %w", contentErr), offerFields)
		}
		contentSubmitted = true
	}

	var offerID string
	if existing.ExternalID != "" {
		if err := client.UpdateOffer(ctx, existing.ExternalID, offerIn); err != nil {
			return fail(fmt.Errorf("pushProductToBol: update offer: %w", err), offerFields)
		}
		offerID = existing.ExternalID
	} else {
		id, createErr := client.CreateOffer(ctx, offerIn)
		if createErr != nil {
			if !client.IsUnknownEAN(createErr) {
				return fail(fmt.Errorf("pushProductToBol: create offer: %w", createErr), offerFields)
			}
			// Content was already submitted above whenever the merchant had
			// any configured -- only fall back to this minimal EAN/Title/
			// Description submission when there was nothing to submit yet
			// (content == nil), so Bol has at least enough to recognize
			// the EAN.
			if !contentSubmitted {
				if contentErr := client.SubmitProductContent(ctx, integrationsDomain.BolProductContentInput{
					EAN: ean, Title: title, Description: product.Description,
				}); contentErr != nil {
					return fail(fmt.Errorf("pushProductToBol: submit product content: %w", contentErr), offerFields)
				}
			}
			id, createErr = client.CreateOffer(ctx, offerIn)
			if createErr != nil {
				return fail(fmt.Errorf("pushProductToBol: create offer after product content: %w", createErr), offerFields)
			}
		}
		offerID = id
	}

	// Bol can 200/202 every call above with no error at all and still
	// refuse to actually list the offer for sale (e.g. a still-missing
	// mandatory content attribute) -- there is no other signal for this
	// anywhere in the push. Best-effort: a failure here is a diagnostic
	// call failing, not the push itself, so it's logged and swallowed
	// rather than turning a genuinely successful push into a failure.
	//
	// Except for a new offer (created or linked by this push, or within
	// BolForSaleRecheckDelay of that): Bol accepts it before its stock is
	// live and can answer "no stock left" for an offer created with
	// stock. Its answer is not asked for then; the recheck_bol_for_sale
	// job asks once the delay has passed.
	now := uc.now()
	note := existing.NotForSaleNote
	recheckAt := existing.ForSaleRecheckAt
	switch {
	case existing.ID == "":
		note = ""
		due := now.Add(channelsDomain.BolForSaleRecheckDelay)
		recheckAt = &due
	case existing.ForSaleCheckPending(now):
	default:
		note = uc.checkNotForSale(ctx, client, offerID)
		recheckAt = nil
	}

	variantID := bolListingVariantID(product, pu.Variant.ID)
	// An offer created or found by EAN here was made for ean; an offer
	// linked before keeps the EAN known for it (checked equal above).
	if existing.ID == "" {
		existing.ExternalEAN = ean
	}
	if existing.ID != "" {
		noteChanged := note != existing.NotForSaleNote
		existing.ExternalID = offerID
		existing.SyncStatus = channelsDomain.SyncStatusSynced
		existing.LastSyncError = ""
		existing.NotForSaleNote = note
		existing.ForSaleRecheckAt = recheckAt
		if err := uc.saveListing(ctx, &existing, &original); err != nil {
			return channelsDomain.ProductChannelListing{}, err
		}
		if noteChanged && note != "" {
			uc.notifyNotForSale(ctx, product, note)
		}
		recordSyncLog(ctx, uc.db, uc.syncLogRepo, uc.outbox, existing, channelsDomain.SyncFlowPush,
			channelsDomain.SyncLogStatusSuccess, "", mergeFields(bolOfferToFields(offerIn), contentAttrs))
		return existing, nil
	}

	listing := channelsDomain.ProductChannelListing{
		ProductID: product.ID, ConnectionID: connectionID,
		Provider: string(integrationsDomain.ProviderBol), ExternalID: offerID, ExternalEAN: existing.ExternalEAN,
		VariantID: variantID, IsVariation: false, SyncStatus: channelsDomain.SyncStatusSynced,
		NotForSaleNote: note, ForSaleRecheckAt: recheckAt,
	}
	if err := uc.saveListing(ctx, &listing, nil); err != nil {
		return channelsDomain.ProductChannelListing{}, err
	}
	if note != "" {
		uc.notifyNotForSale(ctx, product, note)
	}
	recordSyncLog(ctx, uc.db, uc.syncLogRepo, uc.outbox, listing, channelsDomain.SyncFlowPush,
		channelsDomain.SyncLogStatusSuccess, "", mergeFields(bolOfferToFields(offerIn), contentAttrs))
	return listing, nil
}

// refuseEANChange keeps a product whose EAN changed away from its old
// offer: nothing is sent to Bol, the listing is marked as failed with the
// reason (it keeps its offer until the user decides what to do with it)
// and the attempt is logged as failed. A new refusal also raises
// channels.bol_offer.push_refused in the same transaction; acting on it,
// HandleBolPushRefusedUseCase sets the old offer to stock 0 and tells the
// shop (GitHub issue 178). A push meeting the refusal the listing already
// shows raises nothing again.
func (uc *PushProductToBolUseCase) refuseEANChange(ctx context.Context, product pmsDomain.Product, pu variantPush,
	original, listing channelsDomain.ProductChannelListing, connectionID, ean string) (channelsDomain.ProductChannelListing, error) {
	cause := fmt.Errorf("%w: from %s to %s", channelsDomain.ErrBolOfferEANChanged, listing.ExternalEAN, ean)
	listing.SyncStatus = channelsDomain.SyncStatusError
	listing.LastSyncError = cause.Error()
	newRefusal := listing.SyncStatus != original.SyncStatus || listing.LastSyncError != original.LastSyncError
	if newRefusal || listing.ExternalEAN != original.ExternalEAN {
		err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
			listing.TenantID = tenant.IDFromContext(ctx)
			if err := uc.listingRepo.Update(ctx, &listing); err != nil {
				return err
			}
			if err := recordListingUpdated(ctx, uc.outbox, original, listing); err != nil {
				return err
			}
			if !newRefusal {
				return nil
			}
			return eventrecord.Record(ctx, uc.outbox, events.BolOfferPushRefused, listing.ID, eventrecord.Data{
				"product_id": product.ID, "product_name": product.Name, "connection_id": connectionID,
				"offer_id": listing.ExternalID, "offer_ean": listing.ExternalEAN, "ean": ean, "reason": cause.Error(),
			})
		})
		if err != nil {
			return channelsDomain.ProductChannelListing{}, err
		}
	}
	uc.recordFailure(ctx, product, pu, listing, connectionID, cause, map[string]string{"ean": ean, "offer_ean": listing.ExternalEAN})
	return channelsDomain.ProductChannelListing{}, fmt.Errorf("pushProductToBol: %w", cause)
}

// offerHolder reports whether another listing on this connection already
// holds offerID, and that listing's product name. Bol found the offer by
// ean, so a holder that did not know its offer's EAN yet learns it here --
// its own next push then sees whether its product still carries it.
func (uc *PushProductToBolUseCase) offerHolder(ctx context.Context, connectionID, offerID, ean string) (string, bool, error) {
	var name string
	var held bool
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		holder, err := uc.listingRepo.FindByExternalID(ctx, connectionID, offerID)
		if errors.Is(err, channelsDomain.ErrListingNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		held = true
		name = holder.ProductID
		if p, err := uc.productRepo.FindByID(ctx, holder.ProductID); err == nil {
			name = p.Name
		} else if !errors.Is(err, pmsDomain.ErrProductNotFound) {
			return err
		}
		if holder.ExternalEAN != "" {
			return nil
		}
		before := *holder
		holder.ExternalEAN = ean
		if err := uc.listingRepo.Update(ctx, holder); err != nil {
			return err
		}
		return recordListingUpdated(ctx, uc.outbox, before, *holder)
	})
	return name, held, err
}

// checkNotForSale calls Bol's own not-for-sale-reasons diagnostic and
// flattens it into one note string, or "" if the offer is for sale
// everywhere (or the check itself failed -- logged, not propagated, see
// the call site's comment).
func (uc *PushProductToBolUseCase) checkNotForSale(ctx context.Context, client integrationsDomain.BolClient, offerID string) string {
	note, err := bolNotForSaleNote(ctx, client, offerID)
	if err != nil {
		log.Printf("pushProductToBol: get not-for-sale reasons for offer %s: %v", offerID, err)
		return ""
	}
	return note
}

// bolNotForSaleNote asks Bol why offerID is not for sale and flattens the
// reasons into one note ("" when it is for sale everywhere).
func bolNotForSaleNote(ctx context.Context, client integrationsDomain.BolClient, offerID string) (string, error) {
	reasons, err := client.GetNotForSaleReasons(ctx, offerID)
	if err != nil {
		return "", err
	}
	parts := make([]string, len(reasons))
	for i, r := range reasons {
		part := r.CountryCode + ": " + r.Description
		if len(r.MissingAttributes) > 0 {
			part += " (missing: " + strings.Join(r.MissingAttributes, ", ") + ")"
		}
		parts[i] = part
	}
	return strings.Join(parts, "; "), nil
}

// notifyNotForSale is best-effort and non-transactional, called after
// saveListing's own transaction has already committed -- same pattern as
// CreateImportJobUseCase's notifier (see its doc comment): nesting another
// tenant.WithTenant call inside an outer transaction's closure would open
// a second, unrelated transaction rather than participating in the first.
// A notification failure must never undo or fail a push that already
// succeeded.
func (uc *PushProductToBolUseCase) notifyNotForSale(ctx context.Context, product pmsDomain.Product, note string) {
	if _, err := uc.notifier.Execute(ctx, notForSaleNotification(product.ID, product.Name, note)); err != nil {
		log.Printf("pushProductToBol: notify not-for-sale for product %s: %v", product.ID, err)
	}
}

// notForSaleNotification tells the user a product's Bol offer is not for
// sale, with Bol's reason.
func notForSaleNotification(productID, productName, note string) appnotifications.CreateNotificationInput {
	return appnotifications.CreateNotificationInput{
		Type:   notificationsDomain.TypeBolNotForSale,
		Params: map[string]any{"product": productName, "reason": note},
		Link:   "/products/" + productID,
	}
}

// saveListing writes the listing; before is its previous state on an
// update (nil for a create).
func (uc *PushProductToBolUseCase) saveListing(ctx context.Context, l *channelsDomain.ProductChannelListing, before *channelsDomain.ProductChannelListing) error {
	return tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		l.TenantID = tenant.IDFromContext(ctx)
		if before == nil {
			if err := uc.listingRepo.Create(ctx, l); err != nil {
				return err
			}
			return recordListingCreated(ctx, uc.outbox, *l, ListingSourcePush)
		}
		if err := uc.listingRepo.Update(ctx, l); err != nil {
			return err
		}
		return recordListingUpdated(ctx, uc.outbox, *before, *l)
	})
}

// recordVariantFailure records a variant that was not pushed at all.
func (uc *PushProductToBolUseCase) recordVariantFailure(ctx context.Context, product pmsDomain.Product, pu variantPush,
	existing channelsDomain.ProductChannelListing, connectionID string, err error) {
	uc.recordFailure(ctx, product, pu, existing, connectionID, err, nil)
}

// recordFailure writes a failed push of one variant to Sync History. The
// entry names the variant's SKU, so a product with several variants shows
// which one failed even before it has a listing of its own.
func (uc *PushProductToBolUseCase) recordFailure(ctx context.Context, product pmsDomain.Product, pu variantPush,
	existing channelsDomain.ProductChannelListing, connectionID string, err error, fields map[string]string) {
	withSKU := map[string]string{"sku": pu.SKU.SKUCode}
	for k, v := range fields {
		withSKU[k] = v
	}
	recordSyncLog(ctx, uc.db, uc.syncLogRepo, uc.outbox, channelsDomain.ProductChannelListing{
		ID: existing.ID, ProductID: product.ID, ConnectionID: connectionID, VariantID: bolListingVariantID(product, pu.Variant.ID),
		Provider: string(integrationsDomain.ProviderBol), ExternalID: existing.ExternalID,
	}, channelsDomain.SyncFlowPush, channelsDomain.SyncLogStatusError, err.Error(), withSKU)
}

// bolListingVariantID mirrors ProductChannelListing.VariantID's convention:
// nil for a single-SKU product's one listing, set for each variant of a
// multi-variant product. Bol has no "variations" mode to migrate between,
// so there's no third case.
func bolListingVariantID(product pmsDomain.Product, variantID string) *string {
	if !product.HasVariants {
		return nil
	}
	v := variantID
	return &v
}
