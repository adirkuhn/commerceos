package vat

import (
	"fmt"
	"sort"
	"strings"
)

// Tier is which of a country's rates an OSS code charges.
type Tier string

const (
	Standard Tier = "standard"
	Reduced  Tier = "reduced"
)

type euRate struct{ standard, reduced int }

// euRates are the standard and main reduced VAT rates of the EU member
// states, in basis points (0: the country has no reduced rate).
//
// Source: European Commission, "VAT rates applied in the Member States of
// the European Union" (taxation-customs.ec.europa.eu), as known when this
// was written. Rates change; a shop checks and edits them under
// Bookkeeping > VAT > OSS before filing.
var euRates = map[string]euRate{
	"AT": {2000, 1000}, "BE": {2100, 600}, "BG": {2000, 900}, "CY": {1900, 900}, "CZ": {2100, 1200},
	"DE": {1900, 700}, "DK": {2500, 0}, "EE": {2400, 900}, "ES": {2100, 1000}, "FI": {2550, 1350},
	"FR": {2000, 550}, "GR": {2400, 1300}, "HR": {2500, 1300}, "HU": {2700, 500}, "IE": {2300, 1350},
	"IT": {2200, 1000}, "LT": {2100, 900}, "LU": {1700, 800}, "LV": {2100, 1200}, "MT": {1800, 500},
	"NL": {2100, 900}, "PL": {2300, 800}, "PT": {2300, 600}, "RO": {2100, 1100}, "SE": {2500, 1200},
	"SI": {2200, 950}, "SK": {2300, 1900},
}

// EUCountries are the EU member states, sorted.
func EUCountries() []string {
	out := make([]string, 0, len(euRates))
	for c := range euRates {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// IsEU says whether country is an EU member state.
func IsEU(country string) bool {
	_, ok := euRates[strings.ToUpper(strings.TrimSpace(country))]
	return ok
}

func ossKey(country string, t Tier) string {
	return "oss_" + strings.ToLower(country) + "_" + string(t)
}

// OSSSeed is an OSS code per rate of every EU country but home: sales
// codes charging the customer's country's VAT, which report to no box of
// the home return but to the OSS return.
func OSSSeed(home string, from int) []Code {
	home = strings.ToUpper(home)
	var out []Code
	for _, c := range EUCountries() {
		if c == home {
			continue
		}
		r := euRates[c]
		for _, t := range []struct {
			tier Tier
			rate int
		}{{Standard, r.standard}, {Reduced, r.reduced}} {
			if t.rate == 0 {
				continue
			}
			out = append(out, Code{Key: ossKey(c, t.tier), Name: OSSName(c, t.rate), Kind: Sales,
				RateBasisPoints: t.rate, Boxes: []string{}, Active: true, Position: from + len(out), Country: c})
		}
	}
	return out
}

// OSSName names an OSS code after its country and rate ("DE 19%").
func OSSName(country string, rate int) string { return fmt.Sprintf("%s %s%%", country, percent(rate)) }

func percent(bp int) string {
	s := fmt.Sprintf("%d", bp/100)
	if f := bp % 100; f != 0 {
		s += strings.TrimRight(fmt.Sprintf(",%02d", f), "0")
	}
	return s
}

// TierOf is the rate a sales code charges: an OSS code's own, or for a
// home code its box (1a the standard rate, 1b the reduced one).
func TierOf(c Code) (Tier, bool) {
	if c.Country != "" {
		switch {
		case strings.HasSuffix(c.Key, "_"+string(Standard)):
			return Standard, true
		case strings.HasSuffix(c.Key, "_"+string(Reduced)):
			return Reduced, true
		}
		return "", false
	}
	if c.Kind != Sales {
		return "", false
	}
	for _, b := range c.Boxes {
		switch b {
		case "1a":
			return Standard, true
		case "1b":
			return Reduced, true
		}
	}
	return "", false
}

// ForDestination is the sales code a line at code should carry when sold
// to a consumer in country: with OSS on and country another EU state,
// that country's code of the same tier; otherwise the home code of the
// tier. home is the shop's own country. ok is false when the line keeps
// its code.
func ForDestination(codes []Code, code Code, country, home string, oss bool) (Code, bool) {
	tier, ok := TierOf(code)
	if !ok {
		return Code{}, false
	}
	want := ""
	if c := strings.ToUpper(strings.TrimSpace(country)); oss && IsEU(c) && c != strings.ToUpper(home) {
		want = c
	}
	if code.Country == want {
		return Code{}, false
	}
	for _, c := range codes {
		if !c.Active || c.Kind != Sales || c.ID == code.ID {
			continue
		}
		if t, ok := TierOf(c); ok && t == tier && c.Country == want {
			if want != "" || len(c.Boxes) > 0 {
				return c, true
			}
		}
	}
	return Code{}, false
}

// MissingOSS are the OSS codes of home's seed a shop's codes lack (by
// key), placed after them.
func MissingOSS(home string, have []Code) []Code {
	known := map[string]bool{}
	last := 0
	for _, c := range have {
		known[c.Key] = true
		if c.Position >= last {
			last = c.Position + 1
		}
	}
	var out []Code
	for _, c := range OSSSeed(home, 0) {
		if !known[c.Key] {
			c.Position = last + len(out)
			out = append(out, c)
		}
	}
	return out
}
