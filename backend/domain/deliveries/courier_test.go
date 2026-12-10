package deliveries

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validCourier() CourierInput {
	return CourierInput{
		Name: " Snel Koeriers ", Kind: CourierCompany, CurrencyCode: "eur", VATRateBasisPoints: 2100,
		DefaultRate: Rate{FixedMinor: 500},
		MethodRates: map[string]Rate{" cb_frozen_delivery ": {FixedMinor: 300, PerKmMinor: 40}},
	}
}

func TestNewCourier_NormalizesInput(t *testing.T) {
	c, err := NewCourier("t-1", validCourier())

	require.NoError(t, err)
	assert.Equal(t, "Snel Koeriers", c.Name)
	assert.Equal(t, "EUR", c.CurrencyCode)
	assert.True(t, c.Active)
	assert.Equal(t, Rate{FixedMinor: 300, PerKmMinor: 40}, c.MethodRates["cb_frozen_delivery"])
}

func TestNewCourier_Rejects(t *testing.T) {
	cases := map[string]struct {
		mutate func(*CourierInput)
		want   error
	}{
		"no name":          {func(in *CourierInput) { in.Name = "  " }, ErrCourierNameRequired},
		"unknown kind":     {func(in *CourierInput) { in.Kind = "robot" }, ErrCourierInvalidKind},
		"vat below zero":   {func(in *CourierInput) { in.VATRateBasisPoints = -1 }, ErrCourierInvalidVAT},
		"vat over 100%":    {func(in *CourierInput) { in.VATRateBasisPoints = 10001 }, ErrCourierInvalidVAT},
		"bad currency":     {func(in *CourierInput) { in.CurrencyCode = "EU" }, ErrCourierInvalidCurrency},
		"negative default": {func(in *CourierInput) { in.DefaultRate.PerKmMinor = -1 }, ErrCourierInvalidRate},
		"negative method":  {func(in *CourierInput) { in.MethodRates["x"] = Rate{FixedMinor: -5} }, ErrCourierInvalidRate},
		"blank method":     {func(in *CourierInput) { in.MethodRates[" "] = Rate{} }, ErrCourierInvalidRate},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := validCourier()
			tc.mutate(&in)
			_, err := NewCourier("t-1", in)
			assert.True(t, errors.Is(err, tc.want), "got %v", err)
		})
	}
}

func TestCourier_RateFor(t *testing.T) {
	c, err := NewCourier("t-1", validCourier())
	require.NoError(t, err)

	assert.Equal(t, Rate{FixedMinor: 300, PerKmMinor: 40}, c.RateFor("cb_frozen_delivery"))
	assert.Equal(t, Rate{FixedMinor: 500}, c.RateFor("flat_rate"), "a method without its own rate uses the default")
}

func intp(v int) *int { return &v }

func TestRate_Amount(t *testing.T) {
	cases := map[string]struct {
		rate    Rate
		meters  *int
		want    int64
		needsKm bool
	}{
		"fixed only, no distance needed": {Rate{FixedMinor: 500}, nil, 500, false},
		"fixed plus km":                  {Rate{FixedMinor: 300, PerKmMinor: 40}, intp(12_500), 300 + 500, false},
		"km rounds half up":              {Rate{PerKmMinor: 45}, intp(1_010), 45, false},
		"km rounds half up at .5":        {Rate{PerKmMinor: 10}, intp(1_050), 11, false},
		"per km without a distance":      {Rate{FixedMinor: 300, PerKmMinor: 40}, nil, 300, true},
		"zero rate":                      {Rate{}, nil, 0, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, needsKm := tc.rate.Amount(tc.meters)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.needsKm, needsKm)
		})
	}
}
