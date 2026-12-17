package channels

import (
	"context"
	"errors"
	"fmt"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type PushProductToBolInput struct {
	ProductID    string
	ConnectionID string
}

// PushProductToBolUseCase pushes a product to Bol as one offer per
// non-bulk-pool SKU -- unlike PushProductToWooUseCase, Bol has no
// "variation" concept to migrate between, so this is always the flat
// "separate-products" shape: single-SKU products get one offer with
// VariantID nil, multi-variant products get one offer per Variant with
// VariantID set. Additive alongside PushProductToWooUseCase -- doesn't
// touch it.
//
// An EAN unknown to Bol's catalog is handled by submitting Product Content
// first (see domain/integrations.BolClient.SubmitProductContent's doc
// comment on the unverified parts of this) then retrying the offer create.
type PushProductToBolUseCase struct {
	db                  *gorm.DB
	connRepo            integrationsDomain.ConnectionRepository
	bolFactory          integrationsDomain.BolClientFactory
	encSecret           string
	productRepo         pmsDomain.ProductRepository
	variantRepo         pmsDomain.VariantRepository
	skuRepo             pmsDomain.SKURepository
	listingRepo         channelsDomain.ProductChannelListingRepository
	overrideRepo        channelsDomain.BolProductOverrideRepository
	variantOverrideRepo channelsDomain.BolVariantOverrideRepository
	contentRepo         channelsDomain.BolProductContentRepository
	syncLogRepo         channelsDomain.SyncLogRepository
	stockLevel          stockLevelGetter
	notifier            notifier
	outbox              eventrecord.Enqueuer
	vatRates            vatRateResolver
	now                 func() time.Time
}

func NewPushProductToBolUseCase(
	db *gorm.DB,
	connRepo integrationsDomain.ConnectionRepository,
	bolFactory integrationsDomain.BolClientFactory,
	encryptionSecret string,
	productRepo pmsDomain.ProductRepository,
	variantRepo pmsDomain.VariantRepository,
	skuRepo pmsDomain.SKURepository,
	listingRepo channelsDomain.ProductChannelListingRepository,
	overrideRepo channelsDomain.BolProductOverrideRepository,
	variantOverrideRepo channelsDomain.BolVariantOverrideRepository,
	contentRepo channelsDomain.BolProductContentRepository,
	syncLogRepo channelsDomain.SyncLogRepository,
	stockLevel stockLevelGetter,
	notifier notifier,
	outbox eventrecord.Enqueuer,
	vatRates vatRateResolver,
) *PushProductToBolUseCase {
	return &PushProductToBolUseCase{
		db: db, connRepo: connRepo, bolFactory: bolFactory, encSecret: encryptionSecret,
		productRepo: productRepo, variantRepo: variantRepo, skuRepo: skuRepo,
		listingRepo: listingRepo, overrideRepo: overrideRepo, variantOverrideRepo: variantOverrideRepo, contentRepo: contentRepo,
		syncLogRepo: syncLogRepo, stockLevel: stockLevel, notifier: notifier,
		outbox: outbox, vatRates: vatRates, now: time.Now,
	}
}

// WithClock sets the clock that dates a new offer's for-sale recheck
// (tests).
func (uc *PushProductToBolUseCase) WithClock(now func() time.Time) *PushProductToBolUseCase {
	uc.now = now
	return uc
}

// SetOnHold toggles one existing Bol offer's onHoldByRetailer flag via a
// minimal PATCH -- unlike Execute, it never touches price/stock/content, so
// it's safe to call without recomputing any of pushOne's inputs. Used by
// SyncProductToChannelsUseCase to gate/ungate a Bol listing when the local
// product's status crosses the Active boundary.
//
//events:delegated SyncProductToChannelsUseCase.setGatedAt records channels.product_listing.gated/ungated for this on-hold flip; the push itself records its listing and sync events in push_product_to_bol_listing.go
func (uc *PushProductToBolUseCase) SetOnHold(ctx context.Context, connectionID, externalID string, onHold bool) error {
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
		return fmt.Errorf("pushProductToBol.SetOnHold: %w", err)
	}
	secret, err := crypto.Decrypt(uc.encSecret, conn.ConsumerSecretEncrypted)
	if err != nil {
		return fmt.Errorf("pushProductToBol.SetOnHold: decrypt secret: %w", err)
	}
	client, err := uc.bolFactory.NewClient(conn.ConsumerKey, secret)
	if err != nil {
		return fmt.Errorf("pushProductToBol.SetOnHold: build client: %w", err)
	}
	changed, err := uc.offerEANChanged(ctx, client, connectionID, externalID)
	if err != nil {
		return fmt.Errorf("pushProductToBol.SetOnHold: %w", err)
	}
	if changed {
		// The offer was made for an EAN the product no longer has: it is
		// another article's offer now, left alone until the user fixes
		// the link (see BolOfferActions).
		log.Printf("pushProductToBol.SetOnHold: offer %s left alone: the product's EAN changed", externalID)
		return nil
	}
	return client.SetOfferOnHold(ctx, externalID, onHold)
}

// offerEANChanged reports whether the listing holding offerID belongs to a
// variant whose EAN is no longer the one the offer was made for. An offer
// with no listing, or a variant without a valid EAN, counts as unchanged.
func (uc *PushProductToBolUseCase) offerEANChanged(ctx context.Context, client integrationsDomain.BolClient, connectionID, offerID string) (bool, error) {
	var listing channelsDomain.ProductChannelListing
	var current string
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		l, err := uc.listingRepo.FindByExternalID(ctx, connectionID, offerID)
		if errors.Is(err, channelsDomain.ErrListingNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		listing = *l
		reader := bolEANReader{productRepo: uc.productRepo, variantRepo: uc.variantRepo, skuRepo: uc.skuRepo,
			overrideRepo: uc.overrideRepo, variantOverrides: uc.variantOverrideRepo}
		product, variants, err := reader.read(ctx, l.ProductID, connectionID)
		if err != nil {
			return err
		}
		if v, ok := variantNamed(variants, product, l.VariantID); ok {
			current = v.EAN
		}
		return nil
	})
	if err != nil || listing.ID == "" || current == "" {
		return false, err
	}
	if listing.ExternalEAN == "" {
		offer, err := client.GetOffer(ctx, offerID)
		if err != nil {
			return false, fmt.Errorf("read offer: %w", err)
		}
		listing.ExternalEAN = offer.EAN
	}
	return listing.BolOfferEANChanged(current), nil
}

func (uc *PushProductToBolUseCase) Execute(ctx context.Context, in PushProductToBolInput) ([]channelsDomain.ProductChannelListing, error) {
	var conn integrationsDomain.Connection
	var product pmsDomain.Product
	var pushes []variantPush
	var override *channelsDomain.BolProductOverride
	variantOverrides := map[string]*channelsDomain.BolVariantOverride{}
	var content *channelsDomain.BolProductContent
	existingByVariant := map[string]channelsDomain.ProductChannelListing{}
	vatBySKU := map[string]int64{}

	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		c, err := uc.connRepo.FindByID(ctx, in.ConnectionID)
		if err != nil {
			return err
		}
		conn = *c

		p, err := uc.productRepo.FindByID(ctx, in.ProductID)
		if err != nil {
			return err
		}
		product = *p
		if !product.IsSyncableToChannels() {
			return channelsDomain.ErrProductNotSyncable
		}

		variants, err := uc.variantRepo.ListByProduct(ctx, in.ProductID)
		if err != nil {
			return err
		}
		if len(variants) == 0 {
			return channelsDomain.ErrCannotPushVariableProduct
		}
		for _, v := range variants {
			skus, err := uc.skuRepo.ListByVariant(ctx, v.ID)
			if err != nil {
				return err
			}
			if len(skus) != 1 {
				return channelsDomain.ErrCannotPushVariableProduct
			}
			pushes = append(pushes, variantPush{Variant: v, SKU: skus[0]})
		}

		// A bulk pool (UnitType=kilo) SKU is never itself sellable -- same
		// exclusion PushProductToWooUseCase applies.
		sellable := pushes[:0]
		for _, p := range pushes {
			if p.SKU.UnitType != pmsDomain.SKUUnitTypeKilo {
				sellable = append(sellable, p)
			}
		}
		pushes = sellable
		if len(pushes) == 0 {
			return channelsDomain.ErrCannotPushBulkPoolSKU
		}

		override, err = uc.overrideRepo.FindByProductAndConnection(ctx, in.ProductID, in.ConnectionID)
		if err != nil {
			return err
		}

		if product.HasVariants {
			vos, err := uc.variantOverrideRepo.ListByProductAndConnection(ctx, in.ProductID, in.ConnectionID)
			if err != nil {
				return err
			}
			for i := range vos {
				variantOverrides[vos[i].VariantID] = &vos[i]
			}
		}

		content, err = uc.contentRepo.FindByProductAndConnection(ctx, in.ProductID, in.ConnectionID)
		if err != nil {
			return err
		}

		for _, pu := range pushes {
			vat, err := uc.vatRates.RateBasisPoints(ctx, pu.SKU.VATCodeID)
			if err != nil {
				return err
			}
			vatBySKU[pu.SKU.ID] = vat

			variantID := bolListingVariantID(product, pu.Variant.ID)
			l, err := uc.listingRepo.FindByProductVariantAndConnection(ctx, in.ProductID, variantID, in.ConnectionID)
			if err == nil {
				existingByVariant[pu.Variant.ID] = *l
			} else if !errors.Is(err, channelsDomain.ErrListingNotFound) {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("pushProductToBol: %w", err)
	}

	secret, err := crypto.Decrypt(uc.encSecret, conn.ConsumerSecretEncrypted)
	if err != nil {
		return nil, fmt.Errorf("pushProductToBol: decrypt secret: %w", err)
	}
	client, err := uc.bolFactory.NewClient(conn.ConsumerKey, secret)
	if err != nil {
		return nil, fmt.Errorf("pushProductToBol: build client: %w", err)
	}

	economicOperatorID := ""
	if conn.BolEconomicOperatorID != nil {
		economicOperatorID = *conn.BolEconomicOperatorID
	}
	deliveryCode := integrationsDomain.DefaultBolDeliveryCode
	if conn.BolDeliveryCode != nil && *conn.BolDeliveryCode != "" {
		deliveryCode = *conn.BolDeliveryCode
	}
	condition := string(channelsDomain.BolConditionNew)
	fulfilment := string(channelsDomain.BolFulfilmentFBR)
	gpcCode := ""
	if override != nil {
		if override.ConditionCategory != "" {
			condition = string(override.ConditionCategory)
		}
		if override.FulfilmentMethod != "" {
			fulfilment = string(override.FulfilmentMethod)
		}
		if override.GPCCode != nil {
			gpcCode = *override.GPCCode
		}
	}

	// Each variant goes up on its own: one that fails is recorded and the
	// rest are still pushed. Two variants under one EAN would be one offer
	// on Bol, so the later one is refused.
	several := len(pushes) > 1
	var result []channelsDomain.ProductChannelListing
	var failed []string
	var lastErr error
	eanOwner := map[string]string{}
	for _, pu := range pushes {
		vo := channelsDomain.BolOverrideForVariant(override, variantOverrides[pu.Variant.ID], product.HasVariants)
		reference := ""
		if vo != nil && vo.ReferenceOverride != nil {
			reference = *vo.ReferenceOverride
		}
		if ean, err := bolEAN(pu.SKU, vo); err == nil {
			if owner, taken := eanOwner[ean]; taken && owner != pu.Variant.ID {
				err := fmt.Errorf("pushProductToBol: %w", channelsDomain.ErrBolDuplicateEAN)
				uc.recordVariantFailure(ctx, product, pu, existingByVariant[pu.Variant.ID], in.ConnectionID, err)
				failed, lastErr = append(failed, pu.SKU.SKUCode+": "+channelsDomain.ErrBolDuplicateEAN.Error()), err
				continue
			}
			eanOwner[ean] = pu.Variant.ID
		}
		priceIn := channelsDomain.BolPriceInputs{
			RegularPriceMinorUnits: pu.SKU.PriceMinorUnits, ProductVATBasisPoints: vatBySKU[pu.SKU.ID],
			ShippingMinorUnits: conn.BolShippingCostMinorUnits,
		}
		listing, err := uc.pushOne(ctx, client, product, pu, vo, content, existingByVariant[pu.Variant.ID],
			in.ConnectionID, economicOperatorID, condition, fulfilment, deliveryCode, gpcCode, reference, priceIn)
		if err != nil {
			failed, lastErr = append(failed, pu.SKU.SKUCode+": "+bolErrorText(err)), err
			continue
		}
		result = append(result, listing)
	}
	switch {
	case lastErr == nil:
		return result, nil
	case !several:
		return nil, lastErr
	default:
		return result, fmt.Errorf("%w: %s", channelsDomain.ErrBolVariantsFailed, strings.Join(failed, "; "))
	}
}

// bolErrorText is an error's own sentence for the per-variant summary:
// the coded error's message when there is one, else the error text.
func bolErrorText(err error) string {
	if _, msg, ok := errs.CodeOf(err); ok {
		if detail, ok := errs.DetailOf(err); ok {
			return msg + ": " + detail
		}
		return msg
	}
	return err.Error()
}
