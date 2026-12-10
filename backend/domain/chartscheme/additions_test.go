package chartscheme_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The accounts a retail shop needs that RGS 3.8 has no code for come from
// the additions file, not from the official scheme.
func TestDutchRGS_additionsSitInAnOfficialSectionWithAFreeNumber(t *testing.T) {
	s := rgs(t)
	additions := s.Additions()
	require.NotEmpty(t, additions)

	references := map[string]string{}
	for _, it := range s.Official() {
		references[it.Reference] = it.Code
	}
	for _, a := range additions {
		assert.True(t, a.Addition, a.Code)
		assert.Equal(t, 4, a.Level, a.Code)
		parent, ok := s.Item(a.Parent)
		require.True(t, ok, a.Code)
		assert.False(t, parent.Addition, "%s sits in an official section", a.Code)
		assert.Equal(t, 3, parent.Level, a.Code)
		assert.Equal(t, parent.Reference[:4], a.Reference[:4], "%s is numbered within %s", a.Code, parent.Code)
		_, clash := references[a.Reference]
		assert.False(t, clash, "%s's number %s is RGS's own", a.Code, a.Reference)
		references[a.Reference] = a.Code
		assert.Equal(t, a.Parent, a.Taxonomy(), "%s reports under its official section", a.Code)
		assert.Contains(t, s.Accounts(a.Parent), a, "a basic account of its section")
	}
}

func TestDutchRGS_additionsAreFound(t *testing.T) {
	it, ok := rgs(t).Item("WBedAdlTbp")
	require.True(t, ok)
	assert.Equal(t, "Transactiekosten betaalproviders", it.Name)
	assert.Equal(t, "4210045", it.Reference)

	official, ok := rgs(t).Item("WBedAdlBan")
	require.True(t, ok)
	assert.False(t, official.Addition)
	assert.Equal(t, "WBedAdlBan", official.Taxonomy(), "an official code is its own")
}
