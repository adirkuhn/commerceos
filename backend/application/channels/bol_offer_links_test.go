package channels_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// fakeSKUsByGTIN answers SKUsByKeys from a fixed list, matching barcodes
// by GTIN key.
type fakeSKUsByGTIN struct{ skus []pmsDomain.StoredSKU }

func (f *fakeSKUsByGTIN) SKUsByKeys(_ context.Context, _, gtins []string) ([]pmsDomain.StoredSKU, error) {
	var out []pmsDomain.StoredSKU
	for _, s := range f.skus {
		for _, g := range gtins {
			if pmsDomain.GTINKey(s.Barcode) == g {
				out = append(out, s)
			}
		}
	}
	return out, nil
}

func newBolOfferLinks(t *testing.T, h *pushHarness, skus *fakeSKUsByGTIN) *appchannels.BolOfferLinks {
	t.Helper()
	return appchannels.NewBolOfferLinks(newMockGormDB(t, 2), h.productRepo, h.variantRepo, h.skuRepo, h.listingRepo,
		h.overrideRepo, h.variantOvr, h.syncLogRepo, skus)
}

func TestBolOfferLinks_eanChanged_namesTheOfferEANAndWhoCarriesIt(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanB))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA,
			SyncStatus: channelsDomain.SyncStatusError},
	}
	pushedAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	h.syncLogRepo.byListing = map[string][]channelsDomain.SyncLogEntry{"listing-1": {
		{ID: "log-1", Status: channelsDomain.SyncLogStatusError, ErrorMessage: "refused", SyncedAt: pushedAt},
	}}
	skus := &fakeSKUsByGTIN{skus: []pmsDomain.StoredSKU{
		{ID: "sku-1", ProductID: "prod-1", ProductName: "Widget", Barcode: eanB},
		{ID: "sku-2", ProductID: "prod-2", ProductName: "Gadget", Barcode: eanA},
	}}

	links, err := newBolOfferLinks(t, h, skus).List(context.Background(), "prod-1", "conn-1")

	require.NoError(t, err)
	require.Len(t, links, 1)
	l := links[0]
	assert.Equal(t, channelsDomain.BolOfferEANChangedState, l.State)
	assert.Equal(t, eanB, l.EAN)
	assert.Equal(t, "W-1", l.SKUCode)
	require.NotNil(t, l.Listing)
	assert.Equal(t, eanA, l.Listing.ExternalEAN)
	require.Len(t, l.OfferEANProducts, 1, "the product carrying the offer's EAN, not this one")
	assert.Equal(t, appchannels.ProductRef{ProductID: "prod-2", ProductName: "Gadget"}, l.OfferEANProducts[0])
	require.NotNil(t, l.LastPush)
	assert.Equal(t, "log-1", l.LastPush.ID)
}

func TestBolOfferLinks_offerHeldByAnotherProduct(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	h.productRepo.byID["prod-other"] = pmsDomain.Product{ID: "prod-other", Name: "Other widget"}
	h.listingRepo.listByProduct["prod-other"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-other", ProductID: "prod-other", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA},
	}

	links, err := newBolOfferLinks(t, h, &fakeSKUsByGTIN{}).List(context.Background(), "prod-1", "conn-1")

	require.NoError(t, err)
	require.Len(t, links, 1)
	l := links[0]
	assert.Equal(t, channelsDomain.BolOfferLinkedElsewhere, l.State)
	assert.Nil(t, l.Listing)
	require.NotNil(t, l.HeldBy)
	assert.Equal(t, "listing-other", l.HeldBy.ListingID)
	assert.Equal(t, "offer-a", l.HeldBy.OfferID)
	assert.Equal(t, appchannels.ProductRef{ProductID: "prod-other", ProductName: "Other widget"}, l.HeldBy.ProductRef)
}

func TestBolOfferLinks_linkedAndNotLinked(t *testing.T) {
	product, variants, skus := twoBolVariants(eanA, eanB)
	h := newBolPushHarness(product, variants, skus)
	h.listingRepo.listByProduct[product.ID] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: product.ID, ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA, VariantID: strPtr(variants[0].ID)},
	}

	links, err := newBolOfferLinks(t, h, &fakeSKUsByGTIN{}).List(context.Background(), product.ID, "conn-1")

	require.NoError(t, err)
	require.Len(t, links, 2)
	assert.Equal(t, channelsDomain.BolOfferLinked, links[0].State)
	require.NotNil(t, links[0].VariantID)
	assert.Equal(t, variants[0].ID, *links[0].VariantID)
	assert.Equal(t, channelsDomain.BolOfferNotLinked, links[1].State)
	assert.Nil(t, links[1].Listing)
}

func TestBolOfferLinks_missingEANIsShownNotFailed(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(""))

	links, err := newBolOfferLinks(t, h, &fakeSKUsByGTIN{}).List(context.Background(), "prod-1", "conn-1")

	require.NoError(t, err)
	require.Len(t, links, 1)
	assert.Equal(t, "", links[0].EAN)
	assert.Equal(t, channelsDomain.BolOfferNotLinked, links[0].State)
}
