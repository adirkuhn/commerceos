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

// Each variant synced as its own Woo product goes up with the image picked
// on it, and since #388 with that one only: never its sister's.
func TestSyncProductToChannels_separateProductsShowOnlyTheVariantsImage(t *testing.T) {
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
		require.Len(t, call.Product.Images, 1, "no sister variant's image")
		first[call.Product.SKU] = call.Product.Images[0].URL
	}
	require.Equal(t, map[string]string{
		"CARNE-378": "https://cdn.example.com/a.jpg",
		"CARNE-412": "https://cdn.example.com/b.jpg",
	}, first)
}

func TestPushProductToWoo_separateProductsShowOnlyTheVariantsImage(t *testing.T) {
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
		require.Len(t, p.Images, 1, "no sister variant's image")
		first[p.SKU] = p.Images[0].URL
	}
	require.Equal(t, map[string]string{
		"CARNE-378": "https://cdn.example.com/a.jpg",
		"CARNE-412": "https://cdn.example.com/b.jpg",
	}, first)
}

// #388: a product taken off sale updates its separate Woo products too:
// the same images as a sync, only the variant's own.
func TestSyncProductToChannels_notForSaleShowsOnlyTheVariantsImage(t *testing.T) {
	product, variants, skus := twoVariantProduct(false)
	product.Status = pmsDomain.ProductStatusDraft
	pickImages(variants)
	listings := []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: product.ID, ConnectionID: "conn-1", Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "701", VariantID: strPtr(variants[0].ID)},
		{ID: "listing-2", ProductID: product.ID, ConnectionID: "conn-1", Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "702", VariantID: strPtr(variants[1].ID)},
	}
	h := newMultiVariantSyncHarness(product, variants, skus, listings)
	variantImageProduct(h, product)
	uc := h.newSyncUseCase(t, 8)

	require.NoError(t, uc.Execute(context.Background(), product.ID))

	require.Len(t, h.wooClient.updateProductCalled, 2)
	got := map[string][]string{}
	for _, call := range h.wooClient.updateProductCalled {
		for _, img := range call.Product.Images {
			got[call.Product.SKU] = append(got[call.Product.SKU], img.URL)
		}
	}
	require.Equal(t, map[string][]string{
		"CARNE-378": {"https://cdn.example.com/a.jpg"},
		"CARNE-412": {"https://cdn.example.com/b.jpg"},
	}, got)
}

// #388: a variant without a choice of its own shows the images its
// sisters did not choose.
func TestSyncProductToChannels_aVariantWithoutAChoiceShowsTheUnchosenImages(t *testing.T) {
	product, variants, skus := twoVariantProduct(false)
	b := "media-b"
	variants[1].FeaturedMediaID = &b
	listings := []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: product.ID, ConnectionID: "conn-1", Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "701", VariantID: strPtr(variants[0].ID)},
		{ID: "listing-2", ProductID: product.ID, ConnectionID: "conn-1", Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "702", VariantID: strPtr(variants[1].ID)},
	}
	h := newMultiVariantSyncHarness(product, variants, skus, listings)
	variantImageProduct(h, product)
	uc := h.newSyncUseCase(t, 6)

	require.NoError(t, uc.Execute(context.Background(), product.ID))

	got := map[string][]string{}
	for _, call := range h.wooClient.updateProductCalled {
		for _, img := range call.Product.Images {
			got[call.Product.SKU] = append(got[call.Product.SKU], img.URL)
		}
	}
	require.Equal(t, map[string][]string{
		"CARNE-378": {"https://cdn.example.com/main.jpg", "https://cdn.example.com/a.jpg"},
		"CARNE-412": {"https://cdn.example.com/b.jpg"},
	}, got)
}
