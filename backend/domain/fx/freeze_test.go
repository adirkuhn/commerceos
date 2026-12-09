package fx_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/fx"
)

func TestFreeze(t *testing.T) {
	calls := 0
	lookup := func() (int64, error) { calls++; return 1_100_000, nil }

	got, err := fx.Freeze("eur", "EUR", nil, lookup)
	require.NoError(t, err)
	assert.Nil(t, got, "the shop's own currency keeps no rate")

	chosen := int64(1_200_000)
	got, err = fx.Freeze("USD", "EUR", &chosen, lookup)
	require.NoError(t, err)
	assert.Equal(t, int64(1_200_000), *got, "the rate typed in on the draft wins")
	assert.Zero(t, calls)

	got, err = fx.Freeze("USD", "EUR", nil, lookup)
	require.NoError(t, err)
	assert.Equal(t, int64(1_100_000), *got)

	_, err = fx.Freeze("USD", "EUR", nil, func() (int64, error) { return 0, fx.ErrExchangeRateNotFound })
	assert.ErrorIs(t, err, fx.ErrExchangeRateNotFound)
}

func TestCheckChosenRate(t *testing.T) {
	assert.NoError(t, fx.CheckChosenRate(nil))
	ok := int64(1)
	assert.NoError(t, fx.CheckChosenRate(&ok))
	zero := int64(0)
	assert.ErrorIs(t, fx.CheckChosenRate(&zero), fx.ErrInvalidRate)
}
