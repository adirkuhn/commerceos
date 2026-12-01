package layouts_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/layouts"
)

func TestNewLayout_printsEverythingByDefault(t *testing.T) {
	l, err := layouts.New("t-1", layouts.KindInvoice, "Main", input(), now)

	require.NoError(t, err)
	assert.Equal(t, layouts.LogoMedium, l.LogoSize)
	assert.Equal(t, layouts.TextNormal, l.TextSize)
	for _, d := range layouts.SenderDetails {
		assert.True(t, l.ShowsDetail(d), d)
	}
	for _, f := range layouts.Facts {
		assert.True(t, l.ShowsFact(f), f)
	}
	assert.True(t, l.ShowsPaymentText())
}

func TestNewLayout_options(t *testing.T) {
	in := input()
	in.LogoSide, in.LogoSize, in.TextSize = layouts.Center, layouts.LogoLarge, layouts.TextSmall
	in.HiddenDetails = []layouts.SenderDetail{layouts.DetailPhone, layouts.DetailWebsite, layouts.DetailPhone}
	in.HiddenFacts = []layouts.Fact{layouts.FactReference}
	in.HidePaymentText = true

	l, err := layouts.New("t-1", layouts.KindInvoice, "Main", in, now)

	require.NoError(t, err)
	assert.Equal(t, layouts.Center, l.LogoSide)
	assert.Equal(t, layouts.LogoLarge, l.LogoSize)
	assert.Equal(t, layouts.TextSmall, l.TextSize)
	assert.Equal(t, []layouts.SenderDetail{layouts.DetailPhone, layouts.DetailWebsite}, l.HiddenDetails, "kept once, in a fixed order")
	assert.False(t, l.ShowsDetail(layouts.DetailPhone))
	assert.True(t, l.ShowsDetail(layouts.DetailIBAN))
	assert.False(t, l.ShowsFact(layouts.FactReference))
	assert.True(t, l.ShowsFact(layouts.FactDueDate))
	assert.False(t, l.ShowsPaymentText())
}

func TestNewLayout_optionRules(t *testing.T) {
	cases := map[string]struct {
		edit func(*layouts.Input)
		want error
	}{
		"logo size":       {func(in *layouts.Input) { in.LogoSize = "huge" }, layouts.ErrInvalidLogoSize},
		"text size":       {func(in *layouts.Input) { in.TextSize = "tiny" }, layouts.ErrInvalidTextSize},
		"detail":          {func(in *layouts.Input) { in.HiddenDetails = []layouts.SenderDetail{"shoe_size"} }, layouts.ErrInvalidDetail},
		"fact":            {func(in *layouts.Input) { in.HiddenFacts = []layouts.Fact{"weather"} }, layouts.ErrInvalidFact},
		"centred address": {func(in *layouts.Input) { in.AddressSide = layouts.Center }, layouts.ErrInvalidSide},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := input()
			tc.edit(&in)
			_, err := layouts.New("t-1", layouts.KindInvoice, "Main", in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestLayout_zeroValueShowsEverything(t *testing.T) {
	var l layouts.Layout
	assert.True(t, l.ShowsDetail(layouts.DetailCoC))
	assert.True(t, l.ShowsFact(layouts.FactCredits))
	assert.True(t, l.ShowsPaymentText())
}
