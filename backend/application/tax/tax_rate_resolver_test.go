package tax_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptax "github.com/adirkuhn/commerceos/application/tax"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func TestTaxRateResolver_theProductsOwnCodeElseTheDefault(t *testing.T) {
	codes := &stubVATCodes{codes: []vat.Code{
		{ID: "high", Kind: vat.Sales, RateBasisPoints: 2100, IsDefault: true},
		{ID: "low", Kind: vat.Sales, RateBasisPoints: 900},
	}}
	r := apptax.NewTaxRateResolver(codes)
	low := "low"

	bp, err := r.RateBasisPoints(context.Background(), &low)
	require.NoError(t, err)
	assert.Equal(t, int64(900), bp)
	bp, err = r.RateBasisPoints(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, int64(2100), bp)
}

func TestTaxRateResolver_noCodeIsZeroAndNotFound(t *testing.T) {
	r := apptax.NewTaxRateResolver(&stubVATCodes{})

	bp, ok, err := r.Rate(context.Background(), nil)

	require.NoError(t, err)
	assert.Zero(t, bp)
	assert.False(t, ok)
}

func TestTaxRateResolver_propagatesRepoErrors(t *testing.T) {
	_, err := apptax.NewTaxRateResolver(&stubVATCodes{err: errors.New("db down")}).RateBasisPoints(context.Background(), nil)
	require.Error(t, err)
}
