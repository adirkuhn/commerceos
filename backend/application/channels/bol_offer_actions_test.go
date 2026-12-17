package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

// addBolProduct adds a second single-SKU product to the harness.
func addBolProduct(h *pushHarness, id, name, barcode string) {
	h.productRepo.byID[id] = pmsDomain.Product{ID: id, Name: name, Status: pmsDomain.ProductStatusActive}
	h.variantRepo.byProduct[id] = []pmsDomain.Variant{{ID: "var-" + id, ProductID: id}}
	h.skuRepo.byVariant["var-"+id] = []pmsDomain.SKU{{ID: "sku-" + id, SKUCode: "C-" + id, Barcode: barcode, PriceMinorUnits: 1500}}
}

func newBolOfferActions(t *testing.T, h *pushHarness, client *fakeBolClient) *appchannels.BolOfferActions {
	t.Helper()
	pusher := newBolUseCase(t, h, client, 40)
	return appchannels.NewBolOfferActions(newMockGormDB(t, 40), h.connRepo, &fakeBolClientFactory{client: client}, testEncryptionSecret,
		h.productRepo, h.variantRepo, h.skuRepo, h.listingRepo, h.overrideRepo, h.variantOvr, &eventrecordtest.Outbox{}, pusher)
}

// prod-1 now carries EAN B; its listing still holds offer-a, made for A.
func eanChangedHarness() *pushHarness {
	h := newBolPushHarness(singleBolProduct(eanB))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-a", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA,
			SyncStatus: channelsDomain.SyncStatusError},
	}
	return h
}

func TestBolOfferActions_newOffer_zeroesTheOldOfferAndCreatesOneForTheNewEAN(t *testing.T) {
	h := eanChangedHarness()
	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		assert.Equal(t, eanB, in.EAN)
		return "offer-b", nil
	}}

	res, err := newBolOfferActions(t, h, client).NewOffer(context.Background(), appchannels.NewBolOfferInput{
		ConnectionID: "conn-1", ListingID: "listing-a",
	})

	require.NoError(t, err)
	require.NoError(t, res.PushError)
	assert.Equal(t, []fakeSetStockCall{{OfferID: "offer-a", Amount: 0}}, client.setStockCalls, "the old offer's stock goes to 0 by default")
	assert.Empty(t, client.deletedOffers)
	assert.Empty(t, client.updateOfferCalls, "nothing else is sent to the old offer")
	assert.Equal(t, []string{"listing-a"}, h.listingRepo.deleted)
	require.Len(t, h.listingRepo.created, 1)
	assert.Equal(t, "offer-b", h.listingRepo.created[0].ExternalID)
	assert.Equal(t, eanB, h.listingRepo.created[0].ExternalEAN)
}

func TestBolOfferActions_newOffer_canDeleteTheOldOffer(t *testing.T) {
	h := eanChangedHarness()
	client := &fakeBolClient{createOfferFn: func(context.Context, integrationsDomain.BolOfferInput) (string, error) { return "offer-b", nil }}

	_, err := newBolOfferActions(t, h, client).NewOffer(context.Background(), appchannels.NewBolOfferInput{
		ConnectionID: "conn-1", ListingID: "listing-a", OldOffer: channelsDomain.BolOfferDelete,
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"offer-a"}, client.deletedOffers)
	assert.Empty(t, client.setStockCalls)
}

func TestBolOfferActions_newOffer_bolRefusingKeepsTheLink(t *testing.T) {
	h := eanChangedHarness()
	client := &fakeBolClient{setStockErr: assert.AnError}

	_, err := newBolOfferActions(t, h, client).NewOffer(context.Background(), appchannels.NewBolOfferInput{ConnectionID: "conn-1", ListingID: "listing-a"})

	require.ErrorIs(t, err, assert.AnError)
	assert.Empty(t, h.listingRepo.deleted)
}

func TestBolOfferActions_newOffer_refusedWhileTheEANIsUnchanged(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-a", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA},
	}
	client := failOnWrite(t)

	_, err := newBolOfferActions(t, h, client).NewOffer(context.Background(), appchannels.NewBolOfferInput{ConnectionID: "conn-1", ListingID: "listing-a"})

	require.ErrorIs(t, err, channelsDomain.ErrBolOfferEANNotChanged)
	assert.Empty(t, client.setStockCalls, "the offer is left as it is")
	assert.Empty(t, h.listingRepo.deleted)
}

func TestBolOfferActions_newOffer_unknownOfferEANIsReadFromBol(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-a", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a"},
	}
	client := failOnWrite(t)
	client.getOfferFn = func(_ context.Context, id string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{OfferID: id, EAN: eanA}, nil
	}

	_, err := newBolOfferActions(t, h, client).NewOffer(context.Background(), appchannels.NewBolOfferInput{ConnectionID: "conn-1", ListingID: "listing-a"})

	require.ErrorIs(t, err, channelsDomain.ErrBolOfferEANNotChanged)
	assert.Equal(t, []string{"offer-a"}, client.getOfferIDs)
}

func TestBolOfferActions_move_toTheProductCarryingTheOfferEAN(t *testing.T) {
	h := eanChangedHarness()
	addBolProduct(h, "prod-2", "Gadget", eanA)
	var created []string
	client := &fakeBolClient{createOfferFn: func(_ context.Context, in integrationsDomain.BolOfferInput) (string, error) {
		created = append(created, in.EAN)
		return "offer-b", nil
	}}

	res, err := newBolOfferActions(t, h, client).Move(context.Background(), appchannels.MoveBolOfferInput{
		ConnectionID: "conn-1", ListingID: "listing-a", ProductID: "prod-2",
	})

	require.NoError(t, err)
	require.NoError(t, res.PushError)
	moved, err := h.listingRepo.FindByID(context.Background(), "listing-a")
	require.NoError(t, err)
	assert.Equal(t, "prod-2", moved.ProductID)
	assert.Equal(t, "offer-a", moved.ExternalID, "the offer keeps its id")
	require.Len(t, client.updateOfferCalls, 1, "the product carrying the offer's EAN is pushed to it")
	assert.Equal(t, eanA, client.updateOfferCalls[0].EAN)
	assert.Equal(t, []string{eanB}, created, "the product the offer left gets an offer for its own EAN")
	assert.Empty(t, client.setStockCalls)
}

func TestBolOfferActions_move_refusesAProductWithoutTheOfferEAN(t *testing.T) {
	h := eanChangedHarness()
	addBolProduct(h, "prod-3", "Other", "2000000000039")
	client := failOnWrite(t)

	_, err := newBolOfferActions(t, h, client).Move(context.Background(), appchannels.MoveBolOfferInput{
		ConnectionID: "conn-1", ListingID: "listing-a", ProductID: "prod-3",
	})

	require.ErrorIs(t, err, channelsDomain.ErrBolOfferEANMismatch)
	assert.Empty(t, h.listingRepo.updated)
	assert.Empty(t, client.updateOfferCalls)
}

func TestBolOfferActions_move_refusesAVariantThatHasAnOffer(t *testing.T) {
	h := eanChangedHarness()
	addBolProduct(h, "prod-2", "Gadget", eanA)
	h.listingRepo.listByProduct["prod-2"] = []channelsDomain.ProductChannelListing{
		{ID: "listing-x", ProductID: "prod-2", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-x", ExternalEAN: eanA},
	}

	_, err := newBolOfferActions(t, h, failOnWrite(t)).Move(context.Background(), appchannels.MoveBolOfferInput{
		ConnectionID: "conn-1", ListingID: "listing-a", ProductID: "prod-2",
	})

	require.ErrorIs(t, err, channelsDomain.ErrProductAlreadyLinkedToConnection)
}

func TestBolOfferActions_link_checksTheOfferEANOnBol(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	client := failOnWrite(t)
	client.getOfferFn = func(_ context.Context, id string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{OfferID: id, EAN: eanA}, nil
	}

	res, err := newBolOfferActions(t, h, client).Link(context.Background(), appchannels.LinkBolOfferInput{
		ConnectionID: "conn-1", ProductID: "prod-1", OfferID: "offer-a",
	})

	require.NoError(t, err)
	require.NoError(t, res.PushError)
	require.Len(t, h.listingRepo.created, 1)
	assert.Equal(t, "offer-a", h.listingRepo.created[0].ExternalID)
	assert.Equal(t, eanA, h.listingRepo.created[0].ExternalEAN)
	require.Len(t, client.updateOfferCalls, 1, "then the product is pushed to it")
}

func TestBolOfferActions_link_refusesAnOfferOfAnotherEAN(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanB))
	client := failOnWrite(t)
	client.getOfferFn = func(_ context.Context, id string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{OfferID: id, EAN: eanA}, nil
	}

	_, err := newBolOfferActions(t, h, client).Link(context.Background(), appchannels.LinkBolOfferInput{
		ConnectionID: "conn-1", ProductID: "prod-1", OfferID: "offer-a",
	})

	require.ErrorIs(t, err, channelsDomain.ErrBolOfferEANMismatch)
	assert.Empty(t, h.listingRepo.created)
}

func TestBolOfferActions_link_refusesAnOfferHeldByAnotherProduct(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	addBolProduct(h, "prod-2", "Gadget", eanB)
	holder := channelsDomain.ProductChannelListing{ID: "listing-a", ProductID: "prod-2", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA}
	h.listingRepo.listByProduct["prod-2"] = []channelsDomain.ProductChannelListing{holder}
	h.listingRepo.byExternalID = map[string]channelsDomain.ProductChannelListing{"offer-a": holder}
	client := failOnWrite(t)
	client.getOfferFn = func(_ context.Context, id string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{OfferID: id, EAN: eanA}, nil
	}

	_, err := newBolOfferActions(t, h, client).Link(context.Background(), appchannels.LinkBolOfferInput{
		ConnectionID: "conn-1", ProductID: "prod-1", OfferID: "offer-a",
	})

	require.ErrorIs(t, err, channelsDomain.ErrBolOfferLinkedElsewhere)
	assert.Contains(t, err.Error(), "Gadget")
}

func TestBolOfferActions_unlink_keepsTheOfferOnBolWhenAsked(t *testing.T) {
	h := eanChangedHarness()
	client := failOnWrite(t)

	err := newBolOfferActions(t, h, client).Unlink(context.Background(), appchannels.UnlinkBolOfferInput{
		ConnectionID: "conn-1", ListingID: "listing-a", OnBol: channelsDomain.BolOfferKeep,
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"listing-a"}, h.listingRepo.deleted)
	assert.Empty(t, client.setStockCalls)
	assert.Empty(t, client.deletedOffers)
}

func TestBolOfferActions_unlink_onlyListingsOfTheConnection(t *testing.T) {
	h := eanChangedHarness()

	err := newBolOfferActions(t, h, failOnWrite(t)).Unlink(context.Background(), appchannels.UnlinkBolOfferInput{
		ConnectionID: "conn-other", ListingID: "listing-a",
	})

	require.ErrorIs(t, err, channelsDomain.ErrListingNotFound)
	assert.Empty(t, h.listingRepo.deleted)
}

func TestBolOfferActions_unlink_refusesAnUnknownRemoval(t *testing.T) {
	h := eanChangedHarness()
	err := newBolOfferActions(t, h, failOnWrite(t)).Unlink(context.Background(), appchannels.UnlinkBolOfferInput{
		ConnectionID: "conn-1", ListingID: "listing-a", OnBol: "archive",
	})
	require.ErrorIs(t, err, channelsDomain.ErrInvalidBolOfferRemoval)
}

func TestBolOfferActions_search_namesTheLinkedProduct(t *testing.T) {
	h := eanChangedHarness()
	h.listingRepo.byExternalID = map[string]channelsDomain.ProductChannelListing{"offer-a": h.listingRepo.listByProduct["prod-1"][0]}
	client := &fakeBolClient{listOffersFn: func(context.Context, integrationsDomain.BolOfferFilter) ([]integrationsDomain.BolOffer, error) {
		return []integrationsDomain.BolOffer{{OfferID: "offer-a", EAN: eanA, StockAmount: 3}, {OfferID: "offer-z", EAN: eanA}}, nil
	}}

	got, err := newBolOfferActions(t, h, client).Search(context.Background(), "conn-1", integrationsDomain.BolOfferFilter{EAN: " " + eanA + " "})

	require.NoError(t, err)
	assert.Equal(t, []integrationsDomain.BolOfferFilter{{EAN: eanA}}, client.listOffersFilters, "the code is searched as its EAN-13")
	require.Len(t, got, 2)
	require.NotNil(t, got[0].LinkedTo)
	assert.Equal(t, "Widget", got[0].LinkedTo.ProductName)
	assert.Nil(t, got[1].LinkedTo)
}
