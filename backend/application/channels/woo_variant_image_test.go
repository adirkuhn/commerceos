package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// variantImageProduct is twoVariantProduct with three product images and a
// different one picked on each variant.
func variantImageProduct(h *harness, product pmsDomain.Product) {
	h.mediaRepo.byProduct = map[string][]pmsDomain.Media{product.ID: {
		{ID: "media-main", URL: "https://cdn.example.com/main.jpg"},
		{ID: "media-a", URL: "https://cdn.example.com/a.jpg"},
		{ID: "media-b", URL: "https://cdn.example.com/b.jpg"},
	}}
}

func pickImages(variants []pmsDomain.Variant) {
	a, b := "media-a", "media-b"
	variants[0].FeaturedMediaID = &a
	variants[1].FeaturedMediaID = &b
}

// The bug: each variant synced as its own Woo product went up with the
// product's first image as its main one, whatever was picked on the
// variant.
func TestSyncProductToChannels_separateProductsLeadWithTheVariantsImage(t *testing.T) {
	product, variants, skus := twoVariantProduct(false)
	pickImages(variants)
	listings := []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: product.ID, ConnectionID: "conn-1", Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "701", VariantID: strPtr(variants[0].ID)},
		{ID: "listing-2", ProductID: product.ID, ConnectionID: "conn-1", Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "702", VariantID: strPtr(variants[1].ID)},
	}
	h := newMultiVariantSyncHarness(product, variants, skus, listings)
	variantImageProduct(h, product)
	uc := h.newSyncUseCase(t, 6)

	require.NoError(t, uc.Execute(context.Background(), product.ID))

	require.Len(t, h.wooClient.updateProductCalled, 2)
	first := map[string]string{}
	for _, call := range h.wooClient.updateProductCalled {
		require.Len(t, call.Product.Images, 3, "the rest of the gallery still goes along")
		first[call.Product.SKU] = call.Product.Images[0].URL
	}
	require.Equal(t, map[string]string{
		"CARNE-378": "https://cdn.example.com/a.jpg",
		"CARNE-412": "https://cdn.example.com/b.jpg",
	}, first)
}

func TestPushProductToWoo_separateProductsLeadWithTheVariantsImage(t *testing.T) {
	product, variants, skus := twoVariantProduct(false)
	pickImages(variants)
	h := newMultiVariantSyncHarness(product, variants, skus, nil)
	variantImageProduct(h, product)
	uc := appchannels.NewPushProductToWooUseCase(
		newMockGormDB(t, 5), h.connRepo, h.wooFactory, testEncryptionSecret,
		h.productRepo, h.variantRepo, h.skuRepo, h.listingRepo, h.syncLogRepo, &stubStockLevelGetter{}, h.mediaRepo, &stubCategoryLinkResolver{}, &eventrecordtest.Outbox{},
	)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToWooInput{ProductID: product.ID, ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, h.wooClient.createCalled, 2)
	first := map[string]string{}
	for _, p := range h.wooClient.createCalled {
		first[p.SKU] = p.Images[0].URL
	}
	require.Equal(t, map[string]string{
		"CARNE-378": "https://cdn.example.com/a.jpg",
		"CARNE-412": "https://cdn.example.com/b.jpg",
	}, first)
}
