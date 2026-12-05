package customfields_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cf "github.com/adirkuhn/commerceos/domain/customfields"
)

var now = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func def(t *testing.T, in cf.Input) *cf.Definition {
	t.Helper()
	d, err := cf.New("t1", in, 0, now)
	require.NoError(t, err)
	d.ID = "d1"
	return d
}

func TestNew_checks_the_shape(t *testing.T) {
	base := cf.Input{Entity: cf.Invoice, Key: "po_number", Labels: cf.Labels{"en": " PO number "}, Type: cf.Text}
	d, err := cf.New("t1", base, 3, now)
	require.NoError(t, err)
	assert.Equal(t, "PO number", d.Labels["en"])
	assert.Equal(t, 3, d.Position)

	cases := map[string]struct {
		mut  func(*cf.Input)
		want error
	}{
		"unknown entity":      {func(i *cf.Input) { i.Entity = "product" }, cf.ErrUnknownEntity},
		"bad key":             {func(i *cf.Input) { i.Key = "PO number" }, cf.ErrInvalidKey},
		"key starts digit":    {func(i *cf.Input) { i.Key = "1po" }, cf.ErrInvalidKey},
		"no label":            {func(i *cf.Input) { i.Labels = cf.Labels{"en": "  "} }, cf.ErrLabelRequired},
		"unknown language":    {func(i *cf.Input) { i.Labels = cf.Labels{"de": "Nummer"} }, cf.ErrInvalidLabel},
		"unknown type":        {func(i *cf.Input) { i.Type = "money" }, cf.ErrUnknownType},
		"select without opts": {func(i *cf.Input) { i.Type = cf.Select }, cf.ErrOptionsRequired},
		"options on text":     {func(i *cf.Input) { i.Options = []cf.Option{{Key: "a", Labels: cf.Labels{"en": "A"}}} }, cf.ErrOptionsNotAllowed},
		"pdf on customer":     {func(i *cf.Input) { i.Entity, i.ShowOnPDF = cf.Customer, true }, cf.ErrNoPDFForEntity},
		"pdf on incoming":     {func(i *cf.Input) { i.Entity, i.ShowOnPDF = cf.IncomingDocument, true }, cf.ErrNoPDFForEntity},
		"duplicate option key": {func(i *cf.Input) {
			i.Type, i.Options = cf.Select, []cf.Option{{Key: "a", Labels: cf.Labels{"en": "A"}}, {Key: "a", Labels: cf.Labels{"en": "B"}}}
		}, cf.ErrInvalidOption},
		"option without label": {func(i *cf.Input) { i.Type, i.Options = cf.Select, []cf.Option{{Key: "a"}} }, cf.ErrInvalidOption},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			in := base
			c.mut(&in)
			_, err := cf.New("t1", in, 0, now)
			assert.True(t, errors.Is(err, c.want), "got %v", err)
		})
	}
}

func TestRevise_keeps_entity_key_and_type_with_values(t *testing.T) {
	d := def(t, cf.Input{Entity: cf.Quote, Key: "region", Labels: cf.Labels{"en": "Region"}, Type: cf.Select,
		Options: []cf.Option{{Key: "north", Labels: cf.Labels{"en": "North"}}, {Key: "south", Labels: cf.Labels{"en": "South"}}}})

	err := d.Revise(cf.Input{Entity: cf.Invoice, Key: "other", Labels: cf.Labels{"nl": "Regio"}, Type: cf.Text}, true, nil, now)
	assert.ErrorIs(t, err, cf.ErrTypeFixed)

	err = d.Revise(cf.Input{Labels: cf.Labels{"en": "Region"}, Type: cf.Select, Options: []cf.Option{{Key: "north", Labels: cf.Labels{"en": "N"}}}},
		true, []string{"south"}, now)
	assert.ErrorIs(t, err, cf.ErrOptionInUse)

	require.NoError(t, d.Revise(cf.Input{Entity: cf.Invoice, Key: "other", Labels: cf.Labels{"en": "Area", "nl": "Gebied"}, Type: cf.Select,
		Options: []cf.Option{{Key: "north", Labels: cf.Labels{"en": "N"}}}}, true, []string{"north"}, now))
	assert.Equal(t, cf.Quote, d.Entity)
	assert.Equal(t, "region", d.Key)
	assert.Equal(t, "Gebied", d.Label("nl"))
	assert.Equal(t, "Area", d.Label("pt-BR"), "falls back to English")

	require.NoError(t, d.Revise(cf.Input{Labels: cf.Labels{"en": "Area"}, Type: cf.Text}, false, nil, now), "no values: type may change")
}

func TestParse_per_type(t *testing.T) {
	sel := cf.Input{Entity: cf.Invoice, Key: "k", Labels: cf.Labels{"en": "K"}, Type: cf.Select,
		Options: []cf.Option{{Key: "gold", Labels: cf.Labels{"en": "Gold", "nl": "Goud"}}}}
	cases := []struct {
		typ  cf.Type
		raw  string
		want string
		err  error
	}{
		{cf.Text, "  hello  ", "hello", nil},
		{cf.LongText, "line 1\nline 2\n", "line 1\nline 2\n", nil},
		{cf.Number, "12,50", "12.5", nil},
		{cf.Number, "-0007.000", "-7", nil},
		{cf.Number, "0.0", "0", nil},
		{cf.Number, "1e3", "", cf.ErrInvalidValue},
		{cf.Number, "1.1234567", "", cf.ErrInvalidValue},
		{cf.Date, "2026-12-05", "2026-12-05", nil},
		{cf.Date, "05-12-2026", "", cf.ErrInvalidValue},
		{cf.Boolean, "true", "true", nil},
		{cf.Boolean, "1", "", cf.ErrInvalidValue},
		{cf.Select, "gold", "gold", nil},
		{cf.Select, "silver", "", cf.ErrUnknownOption},
		{cf.URL, "https://example.com/a", "https://example.com/a", nil},
		{cf.URL, "ftp://example.com", "", cf.ErrInvalidValue},
		{cf.URL, "example.com", "", cf.ErrInvalidValue},
		{cf.Email, "info@example.com", "info@example.com", nil},
		{cf.Email, "Jan <info@example.com>", "", cf.ErrInvalidValue},
	}
	for _, c := range cases {
		t.Run(string(c.typ)+"/"+c.raw, func(t *testing.T) {
			in := cf.Input{Entity: cf.Invoice, Key: "k", Labels: cf.Labels{"en": "K"}, Type: c.typ}
			if c.typ == cf.Select {
				in = sel
			}
			v, ok, err := cf.Parse(*def(t, in), c.raw)
			if c.err != nil {
				assert.ErrorIs(t, err, c.err)
				return
			}
			require.NoError(t, err)
			assert.True(t, ok)
			assert.Equal(t, c.want, v.String())
			assert.Equal(t, "d1", v.DefinitionID)
		})
	}

	_, ok, err := cf.Parse(*def(t, cf.Input{Entity: cf.Invoice, Key: "k", Labels: cf.Labels{"en": "K"}, Type: cf.Number}), "  ")
	require.NoError(t, err)
	assert.False(t, ok, "empty is no value")

	long := make([]byte, 501)
	for i := range long {
		long[i] = 'a'
	}
	_, _, err = cf.Parse(*def(t, cf.Input{Entity: cf.Invoice, Key: "k", Labels: cf.Labels{"en": "K"}, Type: cf.Text}), string(long))
	assert.ErrorIs(t, err, cf.ErrValueTooLong)
}

func TestDisplay(t *testing.T) {
	sel := def(t, cf.Input{Entity: cf.Invoice, Key: "k", Labels: cf.Labels{"en": "K"}, Type: cf.Select,
		Options: []cf.Option{{Key: "gold", Labels: cf.Labels{"en": "Gold", "nl": "Goud"}}}})
	v, _, _ := cf.Parse(*sel, "gold")
	assert.Equal(t, "Goud", cf.Display(*sel, v, "nl", "Ja", "Nee"))

	b := def(t, cf.Input{Entity: cf.Invoice, Key: "k", Labels: cf.Labels{"en": "K"}, Type: cf.Boolean})
	v, _, _ = cf.Parse(*b, "false")
	assert.Equal(t, "Nee", cf.Display(*b, v, "nl", "Ja", "Nee"))

	d := def(t, cf.Input{Entity: cf.Invoice, Key: "k", Labels: cf.Labels{"en": "K"}, Type: cf.Date})
	v, _, _ = cf.Parse(*d, "2026-01-31")
	assert.Equal(t, "31-01-2026", cf.Display(*d, v, "en", "Yes", "No"))
}

func TestMissing_lists_required_fields_in_use(t *testing.T) {
	archived := now
	defs := []cf.Definition{
		{ID: "a", Input: cf.Input{Labels: cf.Labels{"en": "PO number", "nl": "Inkoopnummer"}, Required: true}},
		{ID: "b", Input: cf.Input{Labels: cf.Labels{"en": "Cost centre"}, Required: true}},
		{ID: "c", Input: cf.Input{Labels: cf.Labels{"en": "Note"}}},
		{ID: "d", Input: cf.Input{Labels: cf.Labels{"en": "Old"}, Required: true}, ArchivedAt: &archived},
	}
	text := "x"
	assert.Equal(t, []string{"Inkoopnummer"}, cf.Missing(defs, []cf.Value{{DefinitionID: "b", Text: &text}}, "nl"))
	assert.Empty(t, cf.Missing(defs, []cf.Value{{DefinitionID: "a", Text: &text}, {DefinitionID: "b", Text: &text}}, "en"))
}

func TestReorder(t *testing.T) {
	defs := []cf.Definition{{ID: "a", Position: 0}, {ID: "b", Position: 1}, {ID: "c", Position: 2}}
	out, err := cf.Reorder(defs, []string{"c", "a", "b"}, now)
	require.NoError(t, err)
	assert.Equal(t, []string{"c", "a", "b"}, []string{out[0].ID, out[1].ID, out[2].ID})
	assert.Equal(t, 0, out[0].Position)

	_, err = cf.Reorder(defs, []string{"a", "b"}, now)
	assert.ErrorIs(t, err, cf.ErrReorderMismatch)
	_, err = cf.Reorder(defs, []string{"a", "a", "b"}, now)
	assert.ErrorIs(t, err, cf.ErrReorderMismatch)
	_, err = cf.Reorder(defs, []string{"a", "b", "x"}, now)
	assert.ErrorIs(t, err, cf.ErrReorderMismatch)
}
