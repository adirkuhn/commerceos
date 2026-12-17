package channels_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

var forSaleNow = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

// noStockYet answers like Bol right after an offer is created: it is
// "offline" for lack of stock although it was created with stock. calls
// counts the questions asked.
func noStockYet(calls *int) func(context.Context, string) ([]integrationsDomain.BolNotForSaleReason, error) {
	return func(context.Context, string) ([]integrationsDomain.BolNotForSaleReason, error) {
		*calls++
		return []integrationsDomain.BolNotForSaleReason{{CountryCode: "NL", Description: "no more stock left"}}, nil
	}
}

func pushAt(t *testing.T, h *pushHarness, client *fakeBolClient, notifier *fakeNotifier, now time.Time) []channelsDomain.ProductChannelListing {
	t.Helper()
	uc := newBolUseCaseWithNotifier(t, h, client, 10, notifier).WithClock(func() time.Time { return now })
	out, err := uc.Execute(context.Background(), appchannels.PushProductToBolInput{ProductID: "prod-1", ConnectionID: "conn-1"})
	require.NoError(t, err)
	return out
}

func TestPushProductToBol_newOffer_forSaleAnswerIsNotTrustedYet(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	calls := 0
	client := &fakeBolClient{
		createOfferFn:       func(context.Context, integrationsDomain.BolOfferInput) (string, error) { return "offer-a", nil },
		notForSaleReasonsFn: noStockYet(&calls),
	}
	notifier := &fakeNotifier{}

	out := pushAt(t, h, client, notifier, forSaleNow)

	require.Len(t, out, 1)
	assert.Zero(t, calls, "Bol is not asked right after the create: its answer would be stale")
	assert.Empty(t, out[0].NotForSaleNote, "a new offer starts without a not-for-sale note")
	require.NotNil(t, out[0].ForSaleRecheckAt)
	assert.Equal(t, forSaleNow.Add(channelsDomain.BolForSaleRecheckDelay), *out[0].ForSaleRecheckAt)
	assert.Empty(t, notifier.calls)
}

func TestPushProductToBol_offerLinkedByEAN_forSaleAnswerIsNotTrustedYet(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	calls := 0
	client := &fakeBolClient{
		findOfferByEANFn:    func(context.Context, string) (string, bool, error) { return "offer-a", true, nil },
		notForSaleReasonsFn: noStockYet(&calls),
	}

	out := pushAt(t, h, client, &fakeNotifier{}, forSaleNow)

	require.Len(t, out, 1)
	assert.Zero(t, calls)
	require.NotNil(t, out[0].ForSaleRecheckAt)
}

func TestPushProductToBol_pushWhileRecheckPending_keepsItPending(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	recheck := forSaleNow.Add(3 * time.Minute)
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{{
		ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA,
		SyncStatus: channelsDomain.SyncStatusSynced, ForSaleRecheckAt: &recheck,
	}}
	calls := 0
	client := &fakeBolClient{notForSaleReasonsFn: noStockYet(&calls)}
	notifier := &fakeNotifier{}

	out := pushAt(t, h, client, notifier, forSaleNow)

	require.Len(t, out, 1)
	assert.Zero(t, calls)
	assert.Empty(t, out[0].NotForSaleNote)
	require.NotNil(t, out[0].ForSaleRecheckAt)
	assert.Equal(t, recheck, *out[0].ForSaleRecheckAt)
	assert.Empty(t, notifier.calls)
}

func TestPushProductToBol_pushAfterRecheckIsDue_checksAndClearsIt(t *testing.T) {
	h := newBolPushHarness(singleBolProduct(eanA))
	recheck := forSaleNow.Add(-time.Minute)
	h.listingRepo.listByProduct["prod-1"] = []channelsDomain.ProductChannelListing{{
		ID: "listing-1", ProductID: "prod-1", ConnectionID: "conn-1", Provider: "bol", ExternalID: "offer-a", ExternalEAN: eanA,
		SyncStatus: channelsDomain.SyncStatusSynced, ForSaleRecheckAt: &recheck,
	}}
	calls := 0
	client := &fakeBolClient{notForSaleReasonsFn: noStockYet(&calls)}
	notifier := &fakeNotifier{}

	out := pushAt(t, h, client, notifier, forSaleNow)

	require.Len(t, out, 1)
	assert.Equal(t, 1, calls)
	assert.Contains(t, out[0].NotForSaleNote, "no more stock left", "the answer is trusted now")
	assert.Nil(t, out[0].ForSaleRecheckAt)
	assert.Len(t, notifier.calls, 1)
}
