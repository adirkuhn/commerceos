package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// Made-up EANs (in-store prefix 20, valid check digits).
const (
	eanA = "2000000000015"
	eanB = "2000000000022"
)

func singleBolProduct(barcode string) (pmsDomain.Product, []pmsDomain.Variant, map[string][]pmsDomain.SKU) {
	product := pmsDomain.Product{ID: "prod-1", Name: "Widget", Status: pmsDomain.ProductStatusActive}
	variants := []pmsDomain.Variant{{ID: "var-1", ProductID: "prod-1"}}
	skus := map[string][]pmsDomain.SKU{"var-1": {{ID: "sku-1", SKUCode: "W-1", Barcode: barcode, PriceMinorUnits: 1999}}}
	return product, variants, skus
}

// failOnWrite is a Bol client that fails the test on any call that would
// change an offer or its content.
func failOnWrite(t *testing.T) *fakeBolClient {
	return &fakeBolClient{createOfferFn: func(context.Context, integrationsDomain.BolOfferInput) (string, error) {
		t.Fatal("must not create an offer")
		return "", nil
	}}
}

func TestPushProductToBol_eanChanged_doesNotPushToTheOldOffer(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanB))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA, SyncStatus: channelsDomain.SyncStatusSynced},
	}
	client := failOnWrite(t)

	_, err := newBolUseCase(t, h, client, 10).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.ErrorIs(t, err, channelsDomain.ErrBolOfferEANChanged)
	assert.Contains(t, err.Error(), "from "+eanA+" to "+eanB)
	assert.Empty(t, client.updateOfferCalls, "no stock or price may go to an offer of another EAN")
	assert.Empty(t, client.contentCalls)
	assert.Empty(t, client.getOfferIDs, "the stored offer EAN is enough, Bol is not asked")

	require.Len(t, h.listingRepo.updated, 1)
	saved := h.listingRepo.updated[0]
	assert.Equal(t, channelsDomain.SyncStatusError, saved.SyncStatus, "the listing needs attention")
	assert.Contains(t, saved.LastSyncError, "from "+eanA+" to "+eanB)
	assert.Equal(t, "offer-a", saved.ExternalID, "the link stays until the user acts on it")
	assert.Equal(t, eanA, saved.ExternalEAN)

	require.Len(t, h.syncLogRepo.created, 1)
	entry := h.syncLogRepo.created[0]
	assert.Equal(t, channelsDomain.SyncLogStatusError, entry.Status, "a refused push is not logged as success")
	require.NotNil(t, entry.ListingID)
	assert.Equal(t, "listing-1", *entry.ListingID)
	assert.Contains(t, entry.ErrorMessage, channelsDomain.ErrBolOfferEANChanged.Error())
}

func TestPushProductToBol_unknownOfferEAN_isReadFromBolAndChecked(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanB))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a"},
	}
	client := failOnWrite(t)
	client.getOfferFn = func(_ context.Context, id string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{OfferID: id, EAN: eanA}, nil
	}

	_, err := newBolUseCase(t, h, client, 10).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.ErrorIs(t, err, channelsDomain.ErrBolOfferEANChanged)
	assert.Equal(t, []string{"offer-a"}, client.getOfferIDs)
	assert.Empty(t, client.updateOfferCalls)
	require.Len(t, h.listingRepo.updated, 1)
	assert.Equal(t, eanA, h.listingRepo.updated[0].ExternalEAN, "the offer's EAN read from Bol is kept")
}

func TestPushProductToBol_unknownOfferEAN_matching_updatesAndStoresIt(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a"},
	}
	client := failOnWrite(t)
	client.getOfferFn = func(_ context.Context, id string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{OfferID: id, EAN: eanA}, nil
	}

	_, err := newBolUseCase(t, h, client, 10).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.updateOfferCalls, 1)
	require.Len(t, h.listingRepo.updated, 1)
	assert.Equal(t, eanA, h.listingRepo.updated[0].ExternalEAN)
}

func TestPushProductToBol_matchingEAN_updatesAsBefore(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA,
			SyncStatus: channelsDomain.SyncStatusError, LastSyncError: "an earlier failure"},
	}
	client := failOnWrite(t)

	_, err := newBolUseCase(t, h, client, 10).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, client.updateOfferCalls, 1)
	assert.Equal(t, eanA, client.updateOfferCalls[0].EAN)
	assert.Empty(t, client.getOfferIDs)
	require.Len(t, h.listingRepo.updated, 1)
	saved := h.listingRepo.updated[0]
	assert.Equal(t, channelsDomain.SyncStatusSynced, saved.SyncStatus)
	assert.Empty(t, saved.LastSyncError, "a good push clears the earlier failure")
	require.Len(t, h.syncLogRepo.created, 1)
	assert.Equal(t, channelsDomain.SyncLogStatusSuccess, h.syncLogRepo.created[0].Status)
}

func TestPushProductToBol_offerFoundByEANHeldByAnotherListing_isNotLinkedTwice(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	h.productRepo.byID["prod-other"] = pmsDomain.Product{ID: "prod-other", Name: "Other widget", Status: pmsDomain.ProductStatusActive}
	holder := channelsDomain.ProductChannelListing{ID: "listing-other", ProductID: "prod-other", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a"}
	h.listingRepo.listByProduct["prod-other"] = []channelsDomain.ProductChannelListing{holder}
	h.listingRepo.byExternalID = map[string]channelsDomain.ProductChannelListing{"offer-a": holder}
	client := failOnWrite(t)
	client.findOfferByEANFn = func(context.Context, string) (string, bool, error) { return "offer-a", true, nil }

	_, err := newBolUseCase(t, h, client, 10).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.ErrorIs(t, err, channelsDomain.ErrBolOfferLinkedElsewhere)
	assert.Contains(t, err.Error(), "Other widget")
	assert.Empty(t, h.listingRepo.created, "no second listing for the same offer (unique per connection)")
	assert.Empty(t, client.updateOfferCalls, "the other product's offer is not touched")
	assert.Empty(t, client.contentCalls)

	require.Len(t, h.syncLogRepo.created, 1)
	entry := h.syncLogRepo.created[0]
	assert.Equal(t, channelsDomain.SyncLogStatusError, entry.Status)
	assert.Equal(t, "prod-1", entry.ProductID, "the failure shows on the product that could not be linked")
	assert.Nil(t, entry.ListingID)
	assert.Contains(t, entry.ErrorMessage, channelsDomain.ErrBolOfferLinkedElsewhere.Error())

	require.Len(t, h.listingRepo.updated, 1, "the holder learns its offer's EAN, so its own push can see the change")
	assert.Equal(t, "listing-other", h.listingRepo.updated[0].ID)
	assert.Equal(t, eanA, h.listingRepo.updated[0].ExternalEAN)
}

func TestPushProductToBol_newOffer_storesItsEAN(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	client := &fakeBolClient{createOfferFn: func(context.Context, integrationsDomain.BolOfferInput) (string, error) { return "offer-new", nil }}

	_, err := newBolUseCase(t, h, client, 10).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, h.listingRepo.created, 1)
	assert.Equal(t, "offer-new", h.listingRepo.created[0].ExternalID)
	assert.Equal(t, eanA, h.listingRepo.created[0].ExternalEAN)
}

func TestPushProductToBol_linkedByEAN_storesItsEAN(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	client := failOnWrite(t)
	client.findOfferByEANFn = func(context.Context, string) (string, bool, error) { return "offer-a", true, nil }

	_, err := newBolUseCase(t, h, client, 10).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	require.Len(t, h.listingRepo.created, 1)
	assert.Equal(t, "offer-a", h.listingRepo.created[0].ExternalID)
	assert.Equal(t, eanA, h.listingRepo.created[0].ExternalEAN)
}

func newBolUseCaseWithOutbox(t *testing.T, h *pushHarness, client integrationsDomain.BolClient, mockTxCount int, outbox *eventrecordtest.Outbox) *appchannels.PushProductToBolUseCase {
	t.Helper()
	return appchannels.NewPushProductToBolUseCase(
		newMockGormDB(t, mockTxCount), h.connRepo, &fakeBolClientFactory{client: client}, testEncryptionSecret,
		h.productRepo, h.variantRepo, h.skuRepo, h.listingRepo, h.overrideRepo, h.variantOvr, h.contentRepo, h.syncLogRepo, h.stockLevel,
		&fakeNotifier{}, outbox, h.vatRates,
	)
}

func TestPushProductToBol_eanChanged_raisesPushRefused(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanB))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA, SyncStatus: channelsDomain.SyncStatusSynced},
	}
	outbox := &eventrecordtest.Outbox{}

	_, err := newBolUseCaseWithOutbox(t, h, failOnWrite(t), 10, outbox).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.ErrorIs(t, err, channelsDomain.ErrBolOfferEANChanged)

	var refused []eventrecordtest.Event
	for _, e := range outbox.Events {
		if e.Subject == events.BolOfferPushRefused.Subject {
			refused = append(refused, e)
		}
	}
	require.Len(t, refused, 1, "got %v", outbox.Subjects())
	assert.Equal(t, "listing-1", refused[0].Payload["entity_id"])
	data := refused[0].Data()
	assert.Equal(t, "prod-1", data["product_id"])
	assert.Equal(t, "Widget", data["product_name"])
	assert.Equal(t, "conn-1", data["connection_id"])
	assert.Equal(t, "offer-a", data["offer_id"])
	assert.Equal(t, eanA, data["offer_ean"])
	assert.Equal(t, eanB, data["ean"])
	assert.Contains(t, data["reason"], channelsDomain.ErrBolOfferEANChanged.Error())
	assert.Contains(t, outbox.Subjects(), events.ProductListingUpdated.Subject, "the listing's error state has its own event")
}

// Every later push of the same product meets the same refusal: the shop
// was told already, so it is not told again on each push.
func TestPushProductToBol_eanChanged_alreadyRefused_raisesNothingNew(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanB))
	refusal := channelsDomain.ErrBolOfferEANChanged.Error() + ": from " + eanA + " to " + eanB
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA,
			SyncStatus: channelsDomain.SyncStatusError, LastSyncError: refusal},
	}
	outbox := &eventrecordtest.Outbox{}

	_, err := newBolUseCaseWithOutbox(t, h, failOnWrite(t), 10, outbox).Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.ErrorIs(t, err, channelsDomain.ErrBolOfferEANChanged)

	assert.NotContains(t, outbox.Subjects(), events.BolOfferPushRefused.Subject)
	assert.Empty(t, h.listingRepo.updated)
}
