package mbimport

import (
	"strings"
	"time"
)

// Party is a Moneybird contact as a customer or supplier here.
type Party struct {
	CompanyName  string `json:"company_name"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	VATNumber    string `json:"vat_number"`
	KVKNumber    string `json:"kvk_number"`
	IBAN         string `json:"iban"`
	ClientNumber string `json:"client_number"`
	Street       string `json:"street"`
	Street2      string `json:"street2"`
	PostalCode   string `json:"postal_code"`
	City         string `json:"city"`
	Country      string `json:"country"`
	// CreatedAt is when the contact was made in Moneybird; the customer
	// or supplier made from it keeps it as its own creation date.
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// PartyOf reads a contact. The invoices address is the email when the
// contact has no general one.
func PartyOf(c Contact) Party {
	email := Text(c.Email)
	if email == "" {
		// The invoices address may list several, separated by commas.
		email = strings.TrimSpace(strings.Split(Text(c.SendInvoicesToEmail), ",")[0])
	}
	return Party{
		CompanyName: Text(c.CompanyName), FirstName: Text(c.Firstname), LastName: Text(c.Lastname),
		Email: email, Phone: Text(c.Phone), VATNumber: Text(c.TaxNumber), KVKNumber: Text(c.ChamberOfCommerce),
		IBAN:         strings.ToUpper(strings.Join(strings.Fields(Text(c.SepaIBAN)), "")),
		ClientNumber: Text(c.CustomerID), Street: Text(c.Address1), Street2: Text(c.Address2),
		PostalCode: Text(c.Zipcode), City: Text(c.City), Country: strings.ToUpper(Text(c.Country)), CreatedAt: c.CreatedAt,
	}
}

// Name is the company name, else the person's name.
func (p Party) Name() string {
	if p.CompanyName != "" {
		return p.CompanyName
	}
	return strings.TrimSpace(p.FirstName + " " + p.LastName)
}

// IsCompany is true for a contact with a company name.
func (p Party) IsCompany() bool { return p.CompanyName != "" }

// Known is a customer or supplier already here, as the importer compares it.
type Known struct {
	ID         string
	Name       string
	Email      string
	Phone      string
	VATNumber  string
	KVKNumber  string
	PostalCode string
	City       string
}

// MatchBy is what made a party the same as a record here.
type MatchBy string

const (
	ByVAT   MatchBy = "vat"
	ByKVK   MatchBy = "kvk"
	ByEmail MatchBy = "email"
	ByPhone MatchBy = "phone"
	// ByName is only the same company name: someone checks it by hand.
	ByName MatchBy = "name"
)

// Automatic is true for a match strong enough to merge without asking.
func (b MatchBy) Automatic() bool { return b != "" && b != ByName }

// Match is the record here a party is, and what showed it.
type Match struct {
	ID string
	By MatchBy
}

// normalID is a VAT or KVK number without case, spaces, dots or dashes.
func normalID(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(strings.NewReplacer(".", "", "-", "").Replace(s)), ""))
}

func normalEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// phoneDigits is the number's last nine digits: a Dutch number is nine
// digits after +31, 0031 or 0, so the ways one number is written compare
// equal. "" for a number too short to tell people apart.
func phoneDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) < 9 {
		return ""
	}
	return d[len(d)-9:]
}

// legalForms are the endings a company name is written with or without.
var legalForms = map[string]bool{"bv": true, "vof": true, "nv": true, "gmbh": true, "ltd": true}

// normalName is a company name without case, punctuation, extra spaces or
// a legal form at the end.
func normalName(s string) string {
	s = strings.ToLower(s)
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '.':
			return -1
		case strings.ContainsRune(",;:!?'\"()&/", r):
			return ' '
		}
		return r
	}, s)
	words := strings.Fields(s)
	for len(words) > 1 && legalForms[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

// Match finds the record here that is this party, so importing never makes
// a second one: the same VAT number, else KVK number, else email, else
// phone number. Only the same company name is a match by name, which is
// never merged without asking.
func (p Party) Match(known []Known) (Match, bool) {
	tries := []struct {
		by   MatchBy
		want string
		get  func(Known) string
	}{
		{ByVAT, normalID(p.VATNumber), func(k Known) string { return normalID(k.VATNumber) }},
		{ByKVK, normalID(p.KVKNumber), func(k Known) string { return normalID(k.KVKNumber) }},
		{ByEmail, normalEmail(p.Email), func(k Known) string { return normalEmail(k.Email) }},
		{ByPhone, phoneDigits(p.Phone), func(k Known) string { return phoneDigits(k.Phone) }},
	}
	if p.IsCompany() {
		tries = append(tries, struct {
			by   MatchBy
			want string
			get  func(Known) string
		}{ByName, normalName(p.CompanyName), func(k Known) string { return normalName(k.Name) }})
	}
	for _, t := range tries {
		if t.want == "" {
			continue
		}
		for _, k := range known {
			if v := t.get(k); v != "" && v == t.want {
				return Match{ID: k.ID, By: t.by}, true
			}
		}
	}
	return Match{}, false
}
