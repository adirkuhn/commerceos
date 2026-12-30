package channels_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
)

type connectionListings []channelsDomain.ProductChannelListing

func (l connectionListings) ListByConnection(_ context.Context, connectionID string) ([]channelsDomain.ProductChannelListing, error) {
	var out []channelsDomain.ProductChannelListing
	for _, x := range l {
		if x.ConnectionID == connectionID {
			out = append(out, x)
		}
	}
	return out, nil
}

type productSyncs struct {
	synced []string
	fail   map[string]error
}

func (s *productSyncs) Execute(_ context.Context, productID string) error {
	s.synced = append(s.synced, productID)
	return s.fail[productID]
}

func resyncListings() connectionListings {
	v1, v2 := "v-1", "v-2"
	return connectionListings{
		{ProductID: "p-1", ConnectionID: "conn-1", VariantID: &v1},
		{ProductID: "p-1", ConnectionID: "conn-1", VariantID: &v2},
		{ProductID: "p-2", ConnectionID: "conn-1"},
		{ProductID: "p-3", ConnectionID: "conn-2"},
	}
}

// #388/#389: every product listed on the connection is synced once, one
// at a time with a pause between, so the shop is not flooded.
func TestResyncWooProducts_syncsEachProductOnceWithAPause(t *testing.T) {
	syncs := &productSyncs{}
	var pauses []time.Duration
	uc := appchannels.NewResyncWooProductsUseCase(appchannels.ResyncWooProductsDeps{
		DB: newMockGormDB(t, 1), Listings: resyncListings(), Products: syncs,
		Pause: time.Second, Sleep: func(d time.Duration) { pauses = append(pauses, d) },
	})

	got, err := uc.Execute(context.Background(), appchannels.ResyncWooProductsInput{ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Equal(t, []string{"p-1", "p-2"}, syncs.synced)
	assert.Equal(t, appchannels.ResyncWooProductsResult{Products: 2, Synced: 2}, *got)
	assert.Equal(t, []time.Duration{time.Second}, pauses, "between products, not after the last")
}

func TestResyncWooProducts_aDryRunSyncsNothing(t *testing.T) {
	syncs := &productSyncs{}
	uc := appchannels.NewResyncWooProductsUseCase(appchannels.ResyncWooProductsDeps{
		DB: newMockGormDB(t, 1), Listings: resyncListings(), Products: syncs, Sleep: func(time.Duration) {},
	})

	got, err := uc.Execute(context.Background(), appchannels.ResyncWooProductsInput{ConnectionID: "conn-1", DryRun: true})

	require.NoError(t, err)
	assert.Empty(t, syncs.synced)
	assert.Equal(t, 2, got.Products)
	assert.Zero(t, got.Synced)
}

// A product that fails is reported and the others still go.
func TestResyncWooProducts_goesOnAfterAFailure(t *testing.T) {
	syncs := &productSyncs{fail: map[string]error{"p-1": errors.New("woo down")}}
	uc := appchannels.NewResyncWooProductsUseCase(appchannels.ResyncWooProductsDeps{
		DB: newMockGormDB(t, 1), Listings: resyncListings(), Products: syncs, Sleep: func(time.Duration) {},
	})

	got, err := uc.Execute(context.Background(), appchannels.ResyncWooProductsInput{ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Equal(t, []string{"p-1", "p-2"}, syncs.synced)
	assert.Equal(t, 1, got.Synced)
	require.Len(t, got.Errors, 1)
	assert.Contains(t, got.Errors[0], "p-1: woo down")
}
