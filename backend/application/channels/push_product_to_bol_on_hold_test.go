package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

func onHoldHarness(barcode, offerEAN string) *pushHarness {
	h := newBolPushHarness(singleBolProduct(barcode))
	h.listingRepo.byExternalID = map[string]channelsDomain.ProductChannelListing{
		"offer-a": {ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: offerEAN},
	}
	return h
}

func TestSetOnHold_flipsTheOfferOfTheProductsEAN(t *testing.T) {
	h := onHoldHarness(eanA, eanA)
	client := &fakeBolClient{}

	require.NoError(t, newBolUseCase(t, h, client, 5).SetOnHold(context.Background(), "conn-1", "offer-a", true))

	assert.Equal(t, []fakeSetOnHoldCall{{OfferID: "offer-a", OnHold: true}}, client.setOnHoldCalls)
}

func TestSetOnHold_eanChanged_leavesTheOldOfferAlone(t *testing.T) {
	for _, onHold := range []bool{true, false} {
		h := onHoldHarness(eanB, eanA)
		client := &fakeBolClient{}

		require.NoError(t, newBolUseCase(t, h, client, 5).SetOnHold(context.Background(), "conn-1", "offer-a", onHold))

		assert.Empty(t, client.setOnHoldCalls, "the offer belongs to another EAN now")
	}
}

func TestSetOnHold_offerEANUnknown_isReadFromBol(t *testing.T) {
	h := onHoldHarness(eanB, "")
	client := &fakeBolClient{getOfferFn: func(_ context.Context, id string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{OfferID: id, EAN: eanA}, nil
	}}

	require.NoError(t, newBolUseCase(t, h, client, 5).SetOnHold(context.Background(), "conn-1", "offer-a", true))

	assert.Equal(t, []string{"offer-a"}, client.getOfferIDs)
	assert.Empty(t, client.setOnHoldCalls)
}
