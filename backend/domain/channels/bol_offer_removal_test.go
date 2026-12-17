package channels_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/channels"
)

func TestParseBolOfferRemoval(t *testing.T) {
	r, err := channels.ParseBolOfferRemoval("")
	require.NoError(t, err)
	assert.Equal(t, channels.BolOfferZeroStock, r, "zero stock is the default")
	for _, s := range []string{"zero_stock", "delete", "keep"} {
		r, err := channels.ParseBolOfferRemoval(s)
		require.NoError(t, err)
		assert.Equal(t, channels.BolOfferRemoval(s), r)
	}
	_, err = channels.ParseBolOfferRemoval("archive")
	assert.ErrorIs(t, err, channels.ErrInvalidBolOfferRemoval)
}
