package recognize

import (
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/adirkuhn/commerceos/domain/bank"
)

// MatchedBy tells which key matched a supplier to a contact.
type MatchedBy string

const (
	ByIBAN        MatchedBy = "iban"
	ByVATNumber   MatchedBy = "vat_number"
	ByKVK         MatchedBy = "kvk"
	ByEmailDomain MatchedBy = "email_domain"
	ByName        MatchedBy = "name"
	// These only back a match (Matches): many companies share an address.
	ByAddress MatchedBy = "address"
	ByZipcode MatchedBy = "zipcode"
	ByPhone   MatchedBy = "phone"
)

// Confidence of a match: a bank account, VAT or KVK number identifies a
// supplier; an email domain or a name only suggests it.
func (b MatchedBy) Confidence() Confidence {
	switch b {
	case ByIBAN, ByVATNumber, ByKVK:
		return Certain
	}
	return Uncertain
}

// freeMail are email domains anyone can have an address at, which say
// nothing about the sender.
var freeMail = map[string]bool{
	"gmail.com": true, "googlemail.com": true, "outlook.com": true, "hotmail.com": true, "hotmail.nl": true, "live.com": true,
	"live.nl": true, "msn.com": true, "yahoo.com": true, "yahoo.nl": true, "icloud.com": true, "me.com": true, "mac.com": true,
	"aol.com": true, "proton.me": true, "protonmail.com": true, "gmx.com": true, "gmx.net": true, "gmx.de": true, "ziggo.nl": true,
	"kpnmail.nl": true, "planet.nl": true, "home.nl": true, "xs4all.nl": true, "telfort.nl": true, "hetnet.nl": true,
	"zonnet.nl": true, "upcmail.nl": true, "web.de": true, "mail.com": true,
}

// legalForms are left out of company names, so "Example Shop B.V." and
// "Example Shop" are the same supplier.
var legalForms = map[string]bool{
	"bv": true, "nv": true, "vof": true, "cv": true, "ltd": true, "limited": true, "gmbh": true, "inc": true, "llc": true,
	"plc": true, "sa": true, "sarl": true, "srl": true, "ag": true, "co": true, "corp": true, "bvba": true, "ug": true,
	"eenmanszaak": true, "the": true,
}

// NormalizeName reduces a company name to compare it: lower case words
// without punctuation and legal forms.
func NormalizeName(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), ".", "")
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := words[:0]
	for _, w := range words {
		if !legalForms[w] {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// NormalizeKVK keeps the digits of a KVK number.
func NormalizeKVK(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// Domain returns the domain of an email address or website that says who
// sent a document: none for free mail.
func Domain(emailOrWebsite string) string {
	s := strings.ToLower(strings.TrimSpace(emailOrWebsite))
	if _, d, ok := strings.Cut(s, "@"); ok {
		s = d
	} else if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			s = u.Hostname()
		}
	} else {
		s, _, _ = strings.Cut(s, "/")
	}
	s = strings.TrimPrefix(strings.Trim(s, ". "), "www.")
	if !strings.Contains(s, ".") || freeMail[s] {
		return ""
	}
	return s
}

// SearchTerms are what to search contacts for to find the supplier: its
// IBAN, VAT and KVK numbers, email domain and the first word of its name.
func (s Supplier) SearchTerms() []string {
	var out []string
	add := func(v string) {
		if v != "" {
			out = append(out, v)
		}
	}
	add(bank.NormalizeIBAN(s.IBAN))
	add(NormalizeVAT(s.VATNumber))
	if kvk := NormalizeKVK(s.KVK); len(kvk) == 8 {
		add(kvk)
	}
	if d := Domain(s.Email); d != "" {
		add("@" + d)
	} else if d := Domain(s.Website); d != "" {
		add("@" + d)
	}
	if words := strings.Fields(NormalizeName(s.Name)); len(words) > 0 {
		add(words[0])
	}
	return out
}

// Candidate is a known supplier the reader may match a document to.
type Candidate struct {
	ID        string
	Name      string
	VATNumber string
	KVK       string
	IBANs     []string
	Emails    []string
	Website   string
	Address1  string
	Zipcode   string
	Phone     string
}

// Match finds the contact that is the supplier among candidates: by IBAN,
// then VAT number, KVK number, email domain and at last company name. It
// never takes a contact that is the administration's own company (self),
// such as one it keeps of itself.
func Match(s Supplier, candidates []Candidate, self Self) (Candidate, MatchedBy, bool) {
	candidates = slices.DeleteFunc(slices.Clone(candidates), self.isContact)
	for _, k := range identifiers(s) {
		for _, c := range candidates {
			if k.want != "" && k.match(c, k.want) {
				return c, k.by, true
			}
		}
	}
	return Candidate{}, "", false
}

// Matches are all the keys of the supplier read that are the candidate's
// too, to tell why it was taken.
func Matches(s Supplier, c Candidate) []MatchedBy {
	keys := append(identifiers(s),
		matchKey{ByAddress, addressKey(s.Address1), func(c Candidate, want string) bool { return addressKey(c.Address1) == want }},
		matchKey{ByZipcode, zipcodeKey(s.Zipcode), func(c Candidate, want string) bool { return zipcodeKey(c.Zipcode) == want }},
		matchKey{ByPhone, phoneKey(s.Phone), func(c Candidate, want string) bool { return phoneKey(c.Phone) == want }})
	var out []MatchedBy
	for _, k := range keys {
		if k.want != "" && k.match(c, k.want) {
			out = append(out, k.by)
		}
	}
	return out
}

func addressKey(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

func zipcodeKey(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

// phoneDigits is how many digits at the end of a phone number tell it
// apart: without the country code or the 0 before it.
const phoneDigits = 9

func phoneKey(s string) string {
	d := NormalizeKVK(s)
	if len(d) < phoneDigits {
		return ""
	}
	return d[len(d)-phoneDigits:]
}

// matchKey is one way to tell that a candidate is the supplier read.
type matchKey struct {
	by    MatchedBy
	want  string
	match func(c Candidate, want string) bool
}

// identifiers are the keys that find a supplier, the surest first.
func identifiers(s Supplier) []matchKey {
	return []matchKey{
		{ByIBAN, bank.NormalizeIBAN(s.IBAN), func(c Candidate, want string) bool {
			for _, a := range c.IBANs {
				if bank.NormalizeIBAN(a) == want {
					return true
				}
			}
			return false
		}},
		{ByVATNumber, NormalizeVAT(s.VATNumber), func(c Candidate, want string) bool { return NormalizeVAT(c.VATNumber) == want }},
		{ByKVK, NormalizeKVK(s.KVK), func(c Candidate, want string) bool { return NormalizeKVK(c.KVK) == want }},
		{ByEmailDomain, cmpOr(Domain(s.Email), Domain(s.Website)), func(c Candidate, want string) bool {
			for _, e := range contactEmails(c) {
				if Domain(e) == want {
					return true
				}
			}
			return false
		}},
		{ByName, NormalizeName(s.Name), func(c Candidate, want string) bool { return NormalizeName(c.Name) == want }},
	}
}

func contactEmails(c Candidate) []string {
	var out []string
	for _, a := range append(slices.Clone(c.Emails), c.Website) {
		out = append(out, strings.FieldsFunc(a, func(r rune) bool { return r == ',' || r == ';' || r == ' ' })...)
	}
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
