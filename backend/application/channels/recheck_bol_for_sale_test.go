package channels_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

func recheckListing(id, productID, offerID string, at time.Time) channelsDomain.ProductChannelListing {
	return channelsDomain.ProductChannelListing{
		ID: id, TenantID: "tenant-1", ProductID: productID, ConnectionID: "conn-1", Provider: "bol",
		ExternalID: offerID, ExternalEAN: eanA, SyncStatus: channelsDomain.SyncStatusSynced, ForSaleRecheckAt: &at,
	}
}

func runRecheck(t *testing.T, repo *stubListingRepo, client *fakeBolClient, notifier *fakeNotifier, outbox *eventrecordtest.Outbox) {
	t.Helper()
	products := &stubChannelsProductRepo{byID: map[string]pmsDomain.Product{
		"prod-1": {ID: "prod-1", Name: "Widget"}, "prod-2": {ID: "prod-2", Name: "Gadget"},
	}}
	uc := appchannels.NewRecheckBolForSaleUseCase(newMockGormDB(t, 10), repo, products, &fakeBolClientSource{client: client}, notifier, outbox,
		func() time.Time { return forSaleNow })
	require.NoError(t, uc.Run(context.Background()))
}

func TestRecheckBolForSale_storesBolsAnswerOnceTheDelayHasPassed(t *testing.T) {
	repo := &stubListingRepo{listByProduct: map[string][]channelsDomain.ProductChannelListing{
		"prod-1": {recheckListing("l-1", "prod-1", "offer-a", forSaleNow.Add(-time.Minute))},
		"prod-2": {recheckListing("l-2", "prod-2", "offer-b", forSaleNow.Add(-time.Minute))},
		"prod-3": {recheckListing("l-3", "prod-3", "offer-c", forSaleNow.Add(time.Minute))},
	}}
	asked := map[string]bool{}
	client := &fakeBolClient{notForSaleReasonsFn: func(_ context.Context, offerID string) ([]integrationsDomain.BolNotForSaleReason, error) {
		asked[offerID] = true
		if offerID == "offer-b" {
			return []integrationsDomain.BolNotForSaleReason{{CountryCode: "NL", Description: "essential information is missing"}}, nil
		}
		return nil, nil
	}}
	notifier := &fakeNotifier{}
	outbox := &eventrecordtest.Outbox{}

	runRecheck(t, repo, client, notifier, outbox)

	assert.Equal(t, map[string]bool{"offer-a": true, "offer-b": true}, asked, "only due rechecks ask Bol")
	byID := map[string]channelsDomain.ProductChannelListing{}
	for _, l := range repo.updated {
		byID[l.ID] = l
	}
	require.Len(t, byID, 2)
	assert.Nil(t, byID["l-1"].ForSaleRecheckAt)
	assert.Empty(t, byID["l-1"].NotForSaleNote, "for sale: no note")
	assert.Nil(t, byID["l-2"].ForSaleRecheckAt)
	assert.Contains(t, byID["l-2"].NotForSaleNote, "essential information is missing")

	require.Len(t, notifier.calls, 1, "only the offer that is really not for sale notifies")
	assert.Equal(t, "Gadget", notifier.calls[0].Params["product"])
	assert.Equal(t, "/products/prod-2", notifier.calls[0].Link)
	require.Len(t, outbox.Events, 1, "a changed note is recorded; clearing the recheck alone is not an event")
	assert.Equal(t, "l-2", outbox.Events[0].Payload["entity_id"])
}

func TestRecheckBolForSale_bolFailing_triesAgainNextRun(t *testing.T) {
	due := forSaleNow.Add(-time.Minute)
	repo := &stubListingRepo{listByProduct: map[string][]channelsDomain.ProductChannelListing{
		"prod-1": {recheckListing("l-1", "prod-1", "offer-a", due)},
	}}
	client := &fakeBolClient{notForSaleReasonsFn: func(context.Context, string) ([]integrationsDomain.BolNotForSaleReason, error) {
		return nil, errors.New("bol: 503")
	}}

	runRecheck(t, repo, client, &fakeNotifier{}, &eventrecordtest.Outbox{})

	assert.Empty(t, repo.updated, "the recheck stays due")
}

func TestRecheckBolForSale_givesUpAfterADayOfFailures(t *testing.T) {
	repo := &stubListingRepo{listByProduct: map[string][]channelsDomain.ProductChannelListing{
		"prod-1": {recheckListing("l-1", "prod-1", "offer-a", forSaleNow.Add(-25*time.Hour))},
	}}
	client := &fakeBolClient{notForSaleReasonsFn: func(context.Context, string) ([]integrationsDomain.BolNotForSaleReason, error) {
		return nil, errors.New("bol: 404")
	}}

	runRecheck(t, repo, client, &fakeNotifier{}, &eventrecordtest.Outbox{})

	require.Len(t, repo.updated, 1)
	assert.Nil(t, repo.updated[0].ForSaleRecheckAt, "the next push checks it instead")
}
