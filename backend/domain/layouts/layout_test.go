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
	return layouts.Input{Name: "  Shop  ", Style: layouts.StyleModern, AccentColor: "#0F766E", Font: layouts.FontSans,
		LogoSide: layouts.Right, AddressSide: layouts.Left, Footer: "  Thank you  "}
}

func TestNewLayout(t *testing.T) {
	l, err := layouts.New("t-1", input(), now)

	require.NoError(t, err)
	assert.Equal(t, "Shop", l.Name)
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
		"no name":      {func(in *layouts.Input) { in.Name = " " }, layouts.ErrNameRequired},
		"long name":    {func(in *layouts.Input) { in.Name = strings.Repeat("x", 81) }, layouts.ErrNameTooLong},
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
			_, err := layouts.New("t-1", in, now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestLayout_Revise(t *testing.T) {
	l, err := layouts.New("t-1", input(), now)
	require.NoError(t, err)
	l.ID = "l-1"
	in := input()
	in.Name = "Renamed"

	require.NoError(t, l.Revise(in, now.Add(time.Hour)))
	assert.Equal(t, "Renamed", l.Name)
	assert.Equal(t, "l-1", l.ID)
	assert.Equal(t, now, l.CreatedAt)
	assert.Equal(t, now.Add(time.Hour), l.UpdatedAt)

	in.Style = "x"
	assert.ErrorIs(t, l.Revise(in, now), layouts.ErrInvalidStyle)
	assert.Equal(t, "Renamed", l.Name, "a refused revision changes nothing")
}

func TestPresets(t *testing.T) {
	ps := layouts.Presets()

	require.Len(t, ps, 3)
	seen := map[layouts.Style]bool{}
	for _, p := range ps {
		_, err := layouts.New("t", p, now)
		assert.NoError(t, err, p.Name)
		seen[p.Style] = true
	}
	assert.Len(t, seen, 3, "one preset per style")
}

func TestResolve(t *testing.T) {
	a := layouts.Layout{ID: "a", Name: "A"}
	b := layouts.Layout{ID: "b", Name: "B", IsDefault: true}
	id := func(s string) *string { return &s }

	assert.Equal(t, "a", layouts.Resolve([]layouts.Layout{a, b}, id("a")).ID, "the document's own")
	assert.Equal(t, "b", layouts.Resolve([]layouts.Layout{a, b}, nil).ID, "else the shop's default")
	assert.Equal(t, "b", layouts.Resolve([]layouts.Layout{a, b}, id("gone")).ID, "a deleted one falls back")
	got := layouts.Resolve(nil, nil)
	assert.Empty(t, got.ID, "no layouts yet: the first preset")
	assert.Equal(t, layouts.Presets()[0].Style, got.Style)
	assert.Equal(t, "a", layouts.Resolve([]layouts.Layout{a}, nil).ID, "no default marked: the first")
}
