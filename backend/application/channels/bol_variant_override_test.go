package channels_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appchannels "github.com/adirkuhn/commerceos/application/channels"
	channelsDomain "github.com/adirkuhn/commerceos/domain/channels"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

func bolVariantOverrides(t *testing.T, txs int) (*appchannels.BolVariantOverrides, *fakeBolVariantOverrideRepo, *fakeOutboxRepo) {
	repo, ob := &fakeBolVariantOverrideRepo{}, &fakeOutboxRepo{}
	variants := &stubChannelsVariantRepo{byProduct: map[string][]pmsDomain.Variant{"prod-1": {{ID: "var-1", ProductID: "prod-1"}}}}
	return appchannels.NewBolVariantOverrides(newMockGormDB(t, txs), repo, variants, ob), repo, ob
}

func TestBolVariantOverrides_SaveStoresAndSyncs(t *testing.T) {
	uc, repo, ob := bolVariantOverrides(t, 1)

	got, err := uc.Save(context.Background(), appchannels.SaveBolVariantOverrideInput{
		ProductID: "prod-1", VariantID: "var-1", ConnectionID: "conn-1",
		EANOverride: strPtr(" 4006381333931 "), NameOverride: strPtr(""),
	})

	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "4006381333931", *got.EANOverride)
	assert.Nil(t, got.NameOverride, "a blank field follows the product")
	require.Len(t, repo.overrides, 1)
	require.Len(t, ob.enqueued, 1, "the product is synced again")
	assert.NotContains(t, string(ob.enqueued[0].Payload), "4006381333931")
}

func TestBolVariantOverrides_SaveAllBlankRemovesIt(t *testing.T) {
	uc, repo, _ := bolVariantOverrides(t, 1)
	repo.overrides = []channelsDomain.BolVariantOverride{{VariantID: "var-1", EANOverride: strPtr("4006381333931")}}

	got, err := uc.Save(context.Background(), appchannels.SaveBolVariantOverrideInput{ProductID: "prod-1", VariantID: "var-1", ConnectionID: "conn-1"})

	require.NoError(t, err)
	assert.Nil(t, got)
	assert.Empty(t, repo.overrides)
	assert.Equal(t, []string{"var-1"}, repo.deleted)
}

func TestBolVariantOverrides_SaveRefused(t *testing.T) {
	uc, repo, _ := bolVariantOverrides(t, 1)
	_, err := uc.Save(context.Background(), appchannels.SaveBolVariantOverrideInput{ProductID: "prod-1", VariantID: "var-9", ConnectionID: "conn-1", NameOverride: strPtr("x")})
	assert.ErrorIs(t, err, pmsDomain.ErrVariantNotFound, "only the product's own variants")

	uc, _, _ = bolVariantOverrides(t, 0)
	zero := int64(0)
	_, err = uc.Save(context.Background(), appchannels.SaveBolVariantOverrideInput{ProductID: "prod-1", VariantID: "var-1", ConnectionID: "conn-1", CustomPriceMinorUnits: &zero})
	assert.ErrorIs(t, err, channelsDomain.ErrBolInvalidCustomPrice)
	assert.Empty(t, repo.overrides)
}
