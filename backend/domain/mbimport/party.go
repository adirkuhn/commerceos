package mbimport

import (
	"strings"
)

// Party is a Moneybird contact as a customer or supplier here.
type Party struct {
	CompanyName  string
	FirstName    string
	LastName     string
	Email        string
	Phone        string
	VATNumber    string
	KVKNumber    string
	ClientNumber string
	Street       string
	Street2      string
	PostalCode   string
	City         string
	Country      string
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
		ClientNumber: Text(c.CustomerID), Street: Text(c.Address1), Street2: Text(c.Address2),
		PostalCode: Text(c.Zipcode), City: Text(c.City), Country: strings.ToUpper(Text(c.Country)),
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
	ID        string
	Name      string
	Email     string
	VATNumber string
	KVKNumber string
}

func normal(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), "-", "")), ""))
}

// SameAs finds the record here that is this party, so importing never
// makes a second one: the same VAT number, else the same KVK number, else
// the same email address.
func (p Party) SameAs(known []Known) (string, bool) {
	match := func(get func(Known) string, want string) (string, bool) {
		if want == "" {
			return "", false
		}
		for _, k := range known {
			if v := get(k); v != "" && v == want {
				return k.ID, true
			}
		}
		return "", false
	}
	if id, ok := match(func(k Known) string { return normal(k.VATNumber) }, normal(p.VATNumber)); ok {
		return id, true
	}
	if id, ok := match(func(k Known) string { return normal(k.KVKNumber) }, normal(p.KVKNumber)); ok {
		return id, true
	}
	return match(func(k Known) string { return strings.ToLower(strings.TrimSpace(k.Email)) }, strings.ToLower(p.Email))
}
