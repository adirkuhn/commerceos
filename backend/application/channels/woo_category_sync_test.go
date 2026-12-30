package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	invapp "github.com/adirkuhn/commerceos/application/inventory"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// #402: a listed product whose shop added "frozen" (5) and "Christmas" (9)
// keeps them; the first sync adds the CommerceOS category (20), the
// second sends no categories at all.
func TestSyncProductToChannels_keepsTheCategoriesTheShopAdded(t *testing.T) {
	product, variant, sku := simplePhysicalProduct()
	categoryID := "cat-1"
	product.CategoryID = &categoryID
	listing := channelsDomain.ProductChannelListing{
		ID: "listing-1", ProductID: product.ID, ConnectionID: "conn-1",
		Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "555",
		SyncStatus: channelsDomain.SyncStatusSynced,
	}
	h := newSyncHarness(product, variant, sku, []channelsDomain.ProductChannelListing{listing})
	h.wooClient.getProductResult = &integrationsDomain.WooProduct{Categories: cats("5", "9")}
	memory := newCategoryMemory()
	sync := func() {
		t.Helper()
		uc := appchannels.NewSyncProductToChannelsUseCase(
			newMockGormDB(t, 40), h.productRepo, h.variantRepo, h.skuRepo, h.listingRepo, h.syncLogRepo,
			h.connRepo, h.wooFactory, testEncryptionSecret, &stubProductPusher{}, h.mediaRepo,
			&stubCategoryLinkResolver{externalID: "20"}, nil, nil, nil, nil, &eventrecordtest.Outbox{},
		).WithWooCategories(memory)
		require.NoError(t, uc.Execute(context.Background(), product.ID))
	}

	sync()
	sync()

	require.Len(t, h.wooClient.updateProductCalled, 2)
	assert.Equal(t, []string{"5", "9", "20"}, ids(h.wooClient.updateProductCalled[0].Product.Categories))
	assert.Nil(t, h.wooClient.updateProductCalled[1].Product.Categories, "unchanged: the shop's list is left alone")
}

// A product without a category says so, so a sync can tell it from a
// category that could not be resolved this time.
func TestSyncProductToChannels_sendsWhetherTheProductHasNoCategory(t *testing.T) {
	product, variant, sku := simplePhysicalProduct()
	listing := channelsDomain.ProductChannelListing{
		ID: "listing-1", ProductID: product.ID, ConnectionID: "conn-1",
		Provider: string(integrationsDomain.ProviderWooCommerce), ExternalID: "555",
		SyncStatus: channelsDomain.SyncStatusSynced,
	}
	h := newSyncHarness(product, variant, sku, []channelsDomain.ProductChannelListing{listing})
	require.NoError(t, h.newSyncUseCase(t, 4).Execute(context.Background(), product.ID))
	require.Len(t, h.wooClient.updateProductCalled, 1)
	assert.True(t, h.wooClient.updateProductCalled[0].Product.CategoryNone)

	categoryID := "cat-1"
	product.CategoryID = &categoryID
	h = newSyncHarness(product, variant, sku, []channelsDomain.ProductChannelListing{listing})
	require.NoError(t, h.newSyncUseCase(t, 4).Execute(context.Background(), product.ID))
	require.Len(t, h.wooClient.updateProductCalled, 1)
	assert.False(t, h.wooClient.updateProductCalled[0].Product.CategoryNone, "a category without a Woo link is not \"none\"")
	assert.Nil(t, h.wooClient.updateProductCalled[0].Product.Categories)
}

// Creating a product still sets its category, and remembers it.
func TestPushProductToWoo_createRemembersTheCategory(t *testing.T) {
	product, variant, sku := simplePhysicalProduct()
	categoryID := "cat-1"
	product.CategoryID = &categoryID
	h := newPushHarness(product, variant, sku)
	h.wooClient.createdWithID = "555"
	memory := newCategoryMemory()

	uc := appchannels.NewPushProductToWooUseCase(
		newMockGormDB(t, 8), h.connRepo, h.wooFactory, testEncryptionSecret,
		h.productRepo, h.variantRepo, h.skuRepo, h.listingRepo, h.syncLogRepo,
		&stubStockLevelGetter{level: &invapp.StockLevel{SKUID: sku.ID, Syncable: 4}}, h.mediaRepo,
		&stubCategoryLinkResolver{externalID: "20"}, &eventrecordtest.Outbox{},
	).WithWooCategories(memory)

	_, err := uc.Execute(context.Background(), appchannels.PushProductToWooInput{ProductID: product.ID, ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, h.wooClient.createCalled, 1)
	assert.Equal(t, []string{"20"}, ids(h.wooClient.createCalled[0].Categories))
	assert.Equal(t, "20", memory.sent["conn-1|555"])
}
