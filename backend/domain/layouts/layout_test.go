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
	l, err := layouts.New("t-1", layouts.KindInvoice, " Main ", input(), now)

	require.NoError(t, err)
	assert.Equal(t, layouts.KindInvoice, l.Kind)
	assert.Equal(t, "Main", l.Name, "trimmed")
	assert.False(t, l.IsDefault, "the service decides the default")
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
			_, err := layouts.New("t-1", layouts.KindInvoice, "Main", in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestLayout_Revise(t *testing.T) {
	l, err := layouts.New("t-1", layouts.KindInvoice, " Main ", input(), now)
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
		_, err := layouts.New("t", layouts.KindQuote, "Main", p, now)
		assert.NoError(t, err, p.Style)
		seen[p.Style] = true
	}
	assert.Len(t, seen, 3, "one preset per style")
}

func TestNewLayout_Kind(t *testing.T) {
	_, err := layouts.New("t-1", "credit_note", "Main", input(), now)
	assert.ErrorIs(t, err, layouts.ErrInvalidKind)
	for _, k := range layouts.Kinds {
		l, err := layouts.New("t-1", k, "Main", input(), now)
		require.NoError(t, err)
		assert.Equal(t, k, l.Kind)
	}
}

func TestNewLayout_Name(t *testing.T) {
	_, err := layouts.New("t-1", layouts.KindQuote, "  ", input(), now)
	assert.ErrorIs(t, err, layouts.ErrNameRequired)
	_, err = layouts.New("t-1", layouts.KindQuote, strings.Repeat("x", 81), input(), now)
	assert.ErrorIs(t, err, layouts.ErrNameTooLong)

	l, err := layouts.New("t-1", layouts.KindQuote, "Main", input(), now)
	require.NoError(t, err)
	require.NoError(t, l.Rename(" Short ", now.Add(time.Hour)))
	assert.Equal(t, "Short", l.Name)
	assert.Equal(t, now.Add(time.Hour), l.UpdatedAt)
	assert.ErrorIs(t, l.Rename("", now), layouts.ErrNameRequired)
	assert.Equal(t, "Short", l.Name, "a refused name changes nothing")
}

func TestFor_TheKindsDefaultElseStandard(t *testing.T) {
	quote := layouts.Layout{ID: "q", Kind: layouts.KindQuote, Style: layouts.StyleModern, IsDefault: true}
	other := layouts.Layout{ID: "q2", Kind: layouts.KindQuote, Style: layouts.StyleCompact}
	invoice := layouts.Layout{ID: "i", Kind: layouts.KindInvoice, Style: layouts.StyleCompact, IsDefault: true}
	all := []layouts.Layout{other, quote, invoice}

	assert.Equal(t, "q", layouts.For(all, layouts.KindQuote).ID)
	assert.Equal(t, "i", layouts.For(all, layouts.KindInvoice).ID)
	order := layouts.For(all, layouts.KindOrder)
	assert.Empty(t, order.ID, "orders have none: the standard layout")
	assert.Equal(t, layouts.KindOrder, order.Kind)
	assert.Equal(t, layouts.Presets()[0].Style, order.Style)
	assert.Equal(t, layouts.LogoMedium, order.LogoSize)
	assert.Equal(t, layouts.Standard(layouts.KindOrder), layouts.For(nil, layouts.KindOrder))
}

func TestChoose(t *testing.T) {
	quote := layouts.Layout{ID: "q", Kind: layouts.KindQuote, IsDefault: true}
	other := layouts.Layout{ID: "q2", Kind: layouts.KindQuote}
	invoice := layouts.Layout{ID: "i", Kind: layouts.KindInvoice, IsDefault: true}
	all := []layouts.Layout{quote, other, invoice}
	id := func(s string) *string { return &s }

	assert.Equal(t, "q2", layouts.Choose(all, id("q2"), layouts.KindQuote).ID, "the document's own pick")
	assert.Equal(t, "q", layouts.Choose(all, nil, layouts.KindQuote).ID, "none picked: the kind's default")
	assert.Equal(t, "q", layouts.Choose(all, id("gone"), layouts.KindQuote).ID, "a pick that is gone: the default")
	assert.Equal(t, "q", layouts.Choose(all, id("i"), layouts.KindQuote).ID, "another kind's layout is not used")
	assert.Empty(t, layouts.Choose(all, nil, layouts.KindOrder).ID, "no order layouts: the standard one")
}

func TestCanDelete(t *testing.T) {
	def := layouts.Layout{ID: "q", Kind: layouts.KindQuote, IsDefault: true}
	other := layouts.Layout{ID: "q2", Kind: layouts.KindQuote}
	invoice := layouts.Layout{ID: "i", Kind: layouts.KindInvoice, IsDefault: true}

	assert.NoError(t, layouts.CanDelete([]layouts.Layout{def, other, invoice}, other), "not the default")
	assert.ErrorIs(t, layouts.CanDelete([]layouts.Layout{def, other, invoice}, def), layouts.ErrDefaultInUse,
		"the default goes last: make another one the default first")
	assert.NoError(t, layouts.CanDelete([]layouts.Layout{def, invoice}, def), "the only one of its kind: back to the standard layout")
}
