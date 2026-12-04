package vat_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/vat"
)

func TestOSSSeed_every_EU_country_but_home(t *testing.T) {
	codes := vat.OSSSeed("NL", 10)
	byKey := map[string]vat.Code{}
	for i, c := range codes {
		byKey[c.Key] = c
		assert.Equal(t, 10+i, c.Position)
		assert.Equal(t, vat.Sales, c.Kind)
		assert.Empty(t, c.Boxes, "OSS codes report to no box of the home return")
		assert.NotEqual(t, "NL", c.Country)
	}
	assert.Equal(t, 1900, byKey["oss_de_standard"].RateBasisPoints)
	assert.Equal(t, "DE", byKey["oss_de_standard"].Country)
	assert.Equal(t, 700, byKey["oss_de_reduced"].RateBasisPoints)
	assert.Equal(t, "FR 5,5%", byKey["oss_fr_reduced"].Name)
	_, dkReduced := byKey["oss_dk_reduced"]
	assert.False(t, dkReduced, "a country without a reduced rate has no reduced code")
	assert.Len(t, vat.EUCountries(), 27)
}

func TestSeedFor_NL_includes_OSS_and_EU_services(t *testing.T) {
	codes := vat.SeedFor("NL", "en")
	keys := map[string]bool{}
	for _, c := range codes {
		keys[c.Key] = true
	}
	assert.True(t, keys["oss_be_standard"])
	assert.True(t, keys["sales_eu_services"])
}

func codes() []vat.Code {
	out := vat.SeedFor("NL", "en")
	for i := range out {
		out[i].ID = out[i].Key
	}
	return out
}

func byKey(cs []vat.Code, key string) vat.Code {
	for _, c := range cs {
		if c.Key == key {
			return c
		}
	}
	return vat.Code{}
}

func TestForDestination(t *testing.T) {
	cs := codes()
	high, low := byKey(cs, "sales_high"), byKey(cs, "sales_low")

	got, ok := vat.ForDestination(cs, high, "de", "NL", true)
	require.True(t, ok)
	assert.Equal(t, "oss_de_standard", got.Key)

	got, ok = vat.ForDestination(cs, low, "BE", "NL", true)
	require.True(t, ok)
	assert.Equal(t, "oss_be_reduced", got.Key)

	_, ok = vat.ForDestination(cs, high, "DE", "NL", false)
	assert.False(t, ok, "without OSS the home rate stays")
	_, ok = vat.ForDestination(cs, high, "NL", "NL", true)
	assert.False(t, ok, "home customers keep the home rate")
	_, ok = vat.ForDestination(cs, high, "US", "NL", true)
	assert.False(t, ok, "outside the EU is not OSS")
	_, ok = vat.ForDestination(cs, byKey(cs, "sales_zero"), "DE", "NL", true)
	assert.False(t, ok, "a code without a tier stays")

	got, ok = vat.ForDestination(cs, byKey(cs, "oss_de_standard"), "NL", "NL", true)
	require.True(t, ok, "back to a home customer")
	assert.Equal(t, "sales_high", got.Key)
	got, ok = vat.ForDestination(cs, byKey(cs, "oss_de_reduced"), "FR", "NL", true)
	require.True(t, ok, "another EU country")
	assert.Equal(t, "oss_fr_reduced", got.Key)
}

func TestMissingOSS(t *testing.T) {
	have := []vat.Code{{Key: "sales_high", Position: 3}, {Key: "oss_de_standard", Position: 4}}
	missing := vat.MissingOSS("NL", have)
	for _, c := range missing {
		assert.NotEqual(t, "oss_de_standard", c.Key)
	}
	require.NotEmpty(t, missing)
	assert.Equal(t, 5, missing[0].Position)
}
