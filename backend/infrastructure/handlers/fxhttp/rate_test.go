package fxhttp_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/fxhttp"
)

func str(s string) *string { return &s }

func TestRate(t *testing.T) {
	assert.Nil(t, fxhttp.Rate(nil))
	m := int64(1_087_600)
	assert.Equal(t, "1.0876", *fxhttp.Rate(&m))
}

func TestParseRate(t *testing.T) {
	got, err := fxhttp.ParseRate(str("1,0876"))
	require.NoError(t, err)
	assert.Equal(t, int64(1_087_600), *got)
	got, err = fxhttp.ParseRate(str(" "))
	require.NoError(t, err)
	assert.Nil(t, got)
	_, err = fxhttp.ParseRate(str("-1"))
	assert.ErrorIs(t, err, fx.ErrInvalidRate)
}

func TestInShopCurrency(t *testing.T) {
	assert.Nil(t, fxhttp.InShopCurrency(100, nil))
	m := int64(1_100_000)
	assert.Equal(t, int64(11000), *fxhttp.InShopCurrency(12100, &m))
}
