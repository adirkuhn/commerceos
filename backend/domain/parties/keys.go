// Package parties tells when two customers, or two suppliers, are the
// same real-world party stored twice: delivered by two sources (a
// bookkeeping import, a web shop, a document read on arrival) or typed in
// twice. Strong identifiers (a VAT number, a Chamber of Commerce number,
// an IBAN, and a customer's own email) link a party a source is about to
// store to the one already here; a name at one postcode, or a name alone
// where nothing else can be compared, only proposes a pair for the shop
// to look at. Merging a pair is always the shop's click.
package parties

import (
	"github.com/adirkuhn/commerceos/domain/vatnumber"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/adirkuhn/commerceos/domain/bank"
)

// alnum is s upper-cased with everything but letters and digits left out:
// how VAT, KVK and IBAN numbers compare, however they are written. The
// database's party_key() is the same, for the indexes it looks them up by.
func alnum(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormVAT is a VAT number as it compares, "" for one too short or without
// a digit to be one (n/a, a dash, a zero).
func NormVAT(s string) string { return vatnumber.Key(s) }

// NormKVK is a Chamber of Commerce number as it compares: its eight
// digits; "" for anything else, and for one of only zeros.
func NormKVK(s string) string {
	v := alnum(s)
	if len(v) != 8 || strings.Trim(v, "0123456789") != "" || strings.Trim(v, "0") == "" {
		return ""
	}
	return v
}

// NormIBAN is an IBAN as it compares; "" when it is not a valid one.
func NormIBAN(s string) string {
	v := bank.NormalizeIBAN(alnum(s))
	if !bank.ValidIBAN(v) {
		return ""
	}
	return v
}

// placeholderLocals are what is typed when there is no address, or what a
// system sends from: never a party's own.
var placeholderLocals = map[string]bool{
	"noreply": true, "no-reply": true, "no_reply": true, "donotreply": true, "do-not-reply": true, "do_not_reply": true,
	"test": true, "none": true, "geen": true, "onbekend": true, "unknown": true, "invalid": true, "nobody": true,
	"null": true, "nomail": true, "no-mail": true, "nvt": true, "na": true,
}

// sharedDomains are domains whose addresses stand for a marketplace or a
// test, not for one buyer or company: a marketplace relays its buyers'
// mail through such addresses (or hands out its own), so two customers
// can carry one.
var sharedDomains = []string{
	"localhost", ".invalid", ".test", ".local", ".example",
	"bol.com", "amazon.com", "amazon.nl", "amazon.de", "amazon.fr", "amazon.co.uk", "amazon.es", "amazon.it", "amazon.be",
	"marketplace.amazon.com", "marketplace.amazon.nl", "marketplace.amazon.de", "marketplace.amazon.fr",
	"marketplace.amazon.co.uk", "marketplace.amazon.es", "marketplace.amazon.it",
	"ebay.com", "members.ebay.com", "ebay.nl", "ebay.de", "etsy.com", "zalando.com", "zalando.nl", "kaufland.de",
	"kaufland-marktplatz.de", "cdiscount.com", "allegro.pl", "fruugo.com",
}

func sharedDomain(d string) bool {
	for _, s := range sharedDomains {
		if strings.HasPrefix(s, ".") {
			if strings.HasSuffix(d, s) {
				return true
			}
			continue
		}
		if d == s || strings.HasSuffix(d, "."+s) {
			return true
		}
	}
	return false
}

// NormEmail is an email address as it compares (trimmed, lower case); ""
// for one that cannot tell a party: not an address, a placeholder
// (noreply@, test@, none@...) or one of a marketplace or a test domain.
func NormEmail(s string) string {
	v := strings.ToLower(strings.TrimSpace(s))
	at := strings.LastIndexByte(v, '@')
	if at <= 0 || at != strings.IndexByte(v, '@') || strings.ContainsAny(v, " ,;<>") {
		return ""
	}
	local, domain := v[:at], v[at+1:]
	if !strings.Contains(domain, ".") && domain != "localhost" {
		return ""
	}
	if placeholderLocals[local] || sharedDomain(domain) {
		return ""
	}
	return v
}

// legalForms are the endings a company name is written with or without.
var legalForms = map[string]bool{
	"bv": true, "vof": true, "nv": true, "cv": true, "gmbh": true, "ag": true, "kg": true, "ltd": true, "llc": true,
	"inc": true, "sa": true, "sarl": true, "sas": true, "srl": true, "bvba": true, "vzw": true, "ug": true, "plc": true,
}

// unaccent is a fresh transformer each call: a transform.Chain keeps
// state between calls, so one shared by goroutines races (and panicked).
func unaccent() transform.Transformer {
	return transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
}

// NormName is a name as it compares: lower case, without accents,
// punctuation, extra spaces or a legal form at the end; "" for one too
// short to tell parties apart.
func NormName(s string) string {
	if out, _, err := transform.String(unaccent(), s); err == nil {
		s = out
	}
	s = strings.ToLower(s)
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '.':
			return -1
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return r
		}
		return ' '
	}, s)
	words := strings.Fields(s)
	for len(words) > 1 && legalForms[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	out := strings.Join(words, " ")
	if len(out) < 3 {
		return ""
	}
	return out
}

// NormPostcode is a postcode as it compares; "" for one too short to be one.
func NormPostcode(s string) string {
	v := alnum(s)
	if len(v) < 4 {
		return ""
	}
	return v
}

// SameCompany tells whether two company names name the same company as
// they compare: case, accents, spaces, punctuation and a legal form at the
// end aside ("Example Shop B.V." is "example shop bv" and "ExampleShop").
// Never for a name too short to tell, nor for no name.
func SameCompany(a, b string) bool {
	na := strings.ReplaceAll(NormName(a), " ", "")
	return na != "" && na == strings.ReplaceAll(NormName(b), " ", "")
}
