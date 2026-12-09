package chartscheme_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/chartscheme"
)

func rgs(t *testing.T) *chartscheme.Scheme {
	t.Helper()
	s, ok := chartscheme.Lookup(chartscheme.DutchRGS)
	require.True(t, ok)
	return s
}

func TestLookup(t *testing.T) {
	s := rgs(t)
	assert.Equal(t, "NL", s.Country)
	assert.Equal(t, "3.8", s.Version)

	_, ok := chartscheme.Lookup("nope")
	assert.False(t, ok)
}

func TestHeadingOf(t *testing.T) {
	s := rgs(t)
	h, ok := s.HeadingOf("BIvaKouVvp")
	require.True(t, ok)
	assert.Equal(t, "BIva", h.Code)
	assert.Equal(t, 2, h.Level)

	h, ok = s.HeadingOf("BIva")
	require.True(t, ok, "a heading is its own heading")
	assert.Equal(t, "BIva", h.Code)

	_, ok = s.HeadingOf("B")
	assert.False(t, ok, "a statement has no heading")
	_, ok = s.HeadingOf("nope")
	assert.False(t, ok)
}

func TestForCountry(t *testing.T) {
	require.Len(t, chartscheme.ForCountry("NL"), 1)
	assert.Empty(t, chartscheme.ForCountry("DE"))
}

func TestItem(t *testing.T) {
	it, ok := rgs(t).Item("BLimBan")
	require.True(t, ok)
	assert.Equal(t, "Tegoeden bij banken", it.Name)
	assert.Equal(t, 3, it.Level)
	assert.Equal(t, "BLim", it.Parent)
	assert.Equal(t, chartscheme.BalanceSheet, it.Side())

	rev, _ := rgs(t).Item("WOmz")
	assert.Equal(t, chartscheme.ProfitAndLoss, rev.Side())
}

func TestHeadings_HoldTheirSectionsInSchemeOrder(t *testing.T) {
	headings := rgs(t).Headings()

	require.NotEmpty(t, headings)
	assert.Equal(t, "BIva", headings[0].Code, "balance sheet first")
	var costs *chartscheme.Heading
	for i := range headings {
		if headings[i].Code == "WBed" {
			costs = &headings[i]
		}
	}
	require.NotNil(t, costs)
	codes := map[string]bool{}
	for _, s := range costs.Sections {
		codes[s.Code] = true
		assert.Equal(t, 3, s.Level)
		assert.True(t, s.Basic)
	}
	assert.True(t, codes["WBedKan"], "office costs")
	assert.True(t, codes["WBedAut"], "car costs")
}

func TestAccounts_AreTheBasicAccountsOfASection(t *testing.T) {
	accounts := rgs(t).Accounts("BLimBan")

	require.NotEmpty(t, accounts)
	for _, a := range accounts {
		assert.Equal(t, 4, a.Level)
		assert.Equal(t, "BLimBan", a.Parent)
		assert.True(t, a.Basic)
		assert.NotEmpty(t, a.Reference, a.Code)
	}
	assert.Empty(t, rgs(t).Accounts("nope"))
}

func TestEveryBasicAccountHasASection(t *testing.T) {
	s := rgs(t)
	for _, h := range s.Headings() {
		for _, sec := range h.Sections {
			for _, a := range s.Accounts(sec.Code) {
				parent, ok := s.Item(a.Parent)
				require.True(t, ok, a.Code)
				assert.Equal(t, 3, parent.Level, a.Code)
			}
		}
	}
}
