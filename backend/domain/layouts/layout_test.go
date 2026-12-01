package layouts_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/layouts"
)

var now = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

func input() layouts.Input {
	return layouts.Input{Style: layouts.StyleModern, AccentColor: "#0F766E", Font: layouts.FontSans,
		LogoSide: layouts.Right, AddressSide: layouts.Left, Footer: "  Thank you  "}
}

func TestNewLayout(t *testing.T) {
	l, err := layouts.New("t-1", layouts.KindInvoice, input(), now)

	require.NoError(t, err)
	assert.Equal(t, layouts.KindInvoice, l.Kind)
	assert.Equal(t, "Thank you", l.Footer)
	assert.Equal(t, "#0f766e", l.AccentColor, "kept lower case")
	assert.Equal(t, "t-1", l.TenantID)
	assert.Equal(t, now, l.CreatedAt)
}

func TestNewLayout_rules(t *testing.T) {
	cases := map[string]struct {
		edit func(*layouts.Input)
		want error
	}{
		"style":        {func(in *layouts.Input) { in.Style = "fancy" }, layouts.ErrInvalidStyle},
		"colour":       {func(in *layouts.Input) { in.AccentColor = "teal" }, layouts.ErrInvalidColor},
		"short colour": {func(in *layouts.Input) { in.AccentColor = "#0f7" }, layouts.ErrInvalidColor},
		"font":         {func(in *layouts.Input) { in.Font = "comic" }, layouts.ErrInvalidFont},
		"logo side":    {func(in *layouts.Input) { in.LogoSide = "top" }, layouts.ErrInvalidSide},
		"address side": {func(in *layouts.Input) { in.AddressSide = "" }, layouts.ErrInvalidSide},
		"long footer":  {func(in *layouts.Input) { in.Footer = strings.Repeat("x", 501) }, layouts.ErrFooterTooLong},
		"logo type":    {func(in *layouts.Input) { in.Logo = &layouts.Logo{ContentType: "image/gif", Data: []byte{1}} }, layouts.ErrInvalidLogo},
		"empty logo":   {func(in *layouts.Input) { in.Logo = &layouts.Logo{ContentType: "image/png"} }, layouts.ErrInvalidLogo},
		"logo too big": {func(in *layouts.Input) {
			in.Logo = &layouts.Logo{ContentType: "image/png", Data: make([]byte, layouts.MaxLogoBytes+1)}
		}, layouts.ErrLogoTooLarge},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := input()
			tc.edit(&in)
			_, err := layouts.New("t-1", layouts.KindInvoice, in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestLayout_Revise(t *testing.T) {
	l, err := layouts.New("t-1", layouts.KindInvoice, input(), now)
	require.NoError(t, err)
	l.ID = "l-1"
	in := input()
	in.Style = layouts.StyleCompact

	require.NoError(t, l.Revise(in, now.Add(time.Hour)))
	assert.Equal(t, layouts.StyleCompact, l.Style)
	assert.Equal(t, "l-1", l.ID)
	assert.Equal(t, now, l.CreatedAt)
	assert.Equal(t, now.Add(time.Hour), l.UpdatedAt)

	in.Style = "x"
	assert.ErrorIs(t, l.Revise(in, now), layouts.ErrInvalidStyle)
	assert.Equal(t, layouts.StyleCompact, l.Style, "a refused revision changes nothing")
}

func TestPresets(t *testing.T) {
	ps := layouts.Presets()

	require.Len(t, ps, 3)
	seen := map[layouts.Style]bool{}
	for _, p := range ps {
		_, err := layouts.New("t", layouts.KindQuote, p, now)
		assert.NoError(t, err, p.Style)
		seen[p.Style] = true
	}
	assert.Len(t, seen, 3, "one preset per style")
}

func TestNewLayout_Kind(t *testing.T) {
	_, err := layouts.New("t-1", "credit_note", input(), now)
	assert.ErrorIs(t, err, layouts.ErrInvalidKind)
	for _, k := range layouts.Kinds {
		l, err := layouts.New("t-1", k, input(), now)
		require.NoError(t, err)
		assert.Equal(t, k, l.Kind)
	}
}

func TestFor_TheKindsOwnElseStandard(t *testing.T) {
	quote := layouts.Layout{ID: "q", Kind: layouts.KindQuote, Style: layouts.StyleModern}
	invoice := layouts.Layout{ID: "i", Kind: layouts.KindInvoice, Style: layouts.StyleCompact}
	all := []layouts.Layout{quote, invoice}

	assert.Equal(t, "q", layouts.For(all, layouts.KindQuote).ID)
	assert.Equal(t, "i", layouts.For(all, layouts.KindInvoice).ID)
	order := layouts.For(all, layouts.KindOrder)
	assert.Empty(t, order.ID, "orders have none: the standard layout")
	assert.Equal(t, layouts.KindOrder, order.Kind)
	assert.Equal(t, layouts.Presets()[0].Style, order.Style)
	assert.Equal(t, layouts.LogoMedium, order.LogoSize)
	assert.Equal(t, layouts.Standard(layouts.KindOrder), layouts.For(nil, layouts.KindOrder))
}
