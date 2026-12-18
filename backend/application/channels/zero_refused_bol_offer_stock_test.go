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
)

const refusedReason = "bol offer EAN changed: from 2000000000015 to 2000000000022"

func refusedListing() channelsDomain.ProductChannelListing {
	return channelsDomain.ProductChannelListing{ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol",
		ExternalID: "offer-a", ExternalEAN: eanA, SyncStatus: channelsDomain.SyncStatusError, LastSyncError: refusedReason}
}

func refusedOffer() appchannels.BolRefusedOffer {
	return appchannels.BolRefusedOffer{ListingID: "listing-1", ConnectionID: "conn-1", OfferID: "offer-a", Reason: refusedReason}
}

func zeroStockFixture(t *testing.T, listing *channelsDomain.ProductChannelListing, client *fakeBolClient, txs int) (*appchannels.ZeroRefusedBolOfferStockUseCase, *eventrecordtest.Outbox) {
	t.Helper()
	repo := &stubListingRepo{listByProduct: map[string][]channelsDomain.ProductChannelListing{}}
	if listing != nil {
		repo.listByProduct[listing.ProductID] = []channelsDomain.ProductChannelListing{*listing}
	}
	outbox := &eventrecordtest.Outbox{}
	return appchannels.NewZeroRefusedBolOfferStockUseCase(newMockGormDB(t, txs), repo, &fakeBolClientSource{client: client}, outbox), outbox
}

func TestZeroRefusedBolOfferStock_setsTheOldOfferToZeroAndRecordsTheStockChange(t *testing.T) {
	l := refusedListing()
	client := &fakeBolClient{getOfferFn: func(_ context.Context, id string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{OfferID: id, EAN: eanA, StockAmount: 7}, nil
	}}
	uc, outbox := zeroStockFixture(t, &l, client, 2)

	zeroed, err := uc.Execute(context.Background(), refusedOffer())

	require.NoError(t, err)
	assert.True(t, zeroed)
	require.Len(t, client.setStockCalls, 1)
	assert.Equal(t, fakeSetStockCall{OfferID: "offer-a", Amount: 0}, client.setStockCalls[0])
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, events.BolOfferStockZeroed.Subject, ev.Subject)
	assert.Equal(t, "listing-1", ev.Payload["entity_id"])
	assert.Equal(t, map[string][2]any{"stock": {float64(7), float64(0)}}, ev.Changes())
	data := ev.Data()
	assert.Equal(t, "prod-1", data["product_id"])
	assert.Equal(t, "conn-1", data["connection_id"])
	assert.Equal(t, "offer-a", data["offer_id"])
	assert.Equal(t, eanA, data["offer_ean"])
}

// Reading the offer's stock is only for the record: when Bol does not
// answer it, the offer is still set to 0, with the stock before unknown.
func TestZeroRefusedBolOfferStock_stockBeforeUnknown_stillSetsZero(t *testing.T) {
	l := refusedListing()
	client := &fakeBolClient{getOfferFn: func(context.Context, string) (integrationsDomain.BolOffer, error) {
		return integrationsDomain.BolOffer{}, assert.AnError
	}}
	uc, outbox := zeroStockFixture(t, &l, client, 2)

	zeroed, err := uc.Execute(context.Background(), refusedOffer())

	require.NoError(t, err)
	assert.True(t, zeroed)
	require.Len(t, client.setStockCalls, 1)
	ev, err := outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, map[string][2]any{"stock": {nil, float64(0)}}, ev.Changes())
}

func TestZeroRefusedBolOfferStock_bolFails_returnsTheErrorForRetry(t *testing.T) {
	l := refusedListing()
	client := &fakeBolClient{setStockErr: assert.AnError}
	uc, outbox := zeroStockFixture(t, &l, client, 1)

	zeroed, err := uc.Execute(context.Background(), refusedOffer())

	require.ErrorIs(t, err, assert.AnError)
	assert.False(t, zeroed)
	assert.Empty(t, outbox.Events)
}

// The shop may fix the EAN, move or replace the offer before the
// refusal is handled: then normal sync owns the offer and it is left alone.
func TestZeroRefusedBolOfferStock_refusalAlreadyResolved_leavesTheOfferAlone(t *testing.T) {
	synced := refusedListing()
	synced.SyncStatus, synced.LastSyncError = channelsDomain.SyncStatusSynced, ""
	moved := refusedListing()
	moved.ExternalID = "offer-b"
	otherError := refusedListing()
	otherError.LastSyncError = "something else"

	for name, l := range map[string]*channelsDomain.ProductChannelListing{
		"pushed fine since": &synced, "offer replaced": &moved, "another error since": &otherError, "listing removed": nil,
	} {
		t.Run(name, func(t *testing.T) {
			client := &fakeBolClient{}
			uc, outbox := zeroStockFixture(t, l, client, 1)

			zeroed, err := uc.Execute(context.Background(), refusedOffer())

			require.NoError(t, err)
			assert.False(t, zeroed)
			assert.Empty(t, client.setStockCalls)
			assert.Empty(t, client.getOfferIDs)
			assert.Empty(t, outbox.Events)
		})
	}
}
