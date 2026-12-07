package mbimporttargets

import (
	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/suppliers"
)

// fill sets dst to v when dst is empty, and reports whether it did.
func fill(dst *string, v string) bool {
	if *dst == "" && v != "" {
		*dst = v
		return true
	}
	return false
}

// fillCustomer is the customer with its empty fields filled from the
// contact. A filled field is never changed, and the address is taken
// only as a whole, when the customer has none, so two addresses are
// never mixed.
func fillCustomer(c customers.Customer, p mbimport.Party) (customers.Customer, bool) {
	changed := false
	set := func(dst *string, v string) { changed = fill(dst, v) || changed }
	set(&c.CompanyName, p.CompanyName)
	if c.Type == "" && p.IsCompany() {
		c.Type, changed = customers.TypeCompany, true
	}
	set(&c.KVKNumber, p.KVKNumber)
	set(&c.VATNumber, p.VATNumber)
	set(&c.Email, p.Email)
	set(&c.FirstName, p.FirstName)
	set(&c.LastName, p.LastName)
	b := &c.Billing
	set(&b.FirstName, p.FirstName)
	set(&b.LastName, p.LastName)
	set(&b.Company, p.CompanyName)
	set(&b.Email, p.Email)
	set(&b.Phone, p.Phone)
	if b.Address1 == "" && p.Street != "" {
		set(&b.Address1, p.Street)
		set(&b.Address2, p.Street2)
		set(&b.Postcode, p.PostalCode)
		set(&b.City, p.City)
		set(&b.Country, p.Country)
	}
	set(&c.Invoicing.IBAN, p.IBAN)
	return c, changed
}

// fillSupplier is the supplier with its empty fields filled from the
// contact, the address taken only as a whole.
func fillSupplier(s suppliers.Supplier, p mbimport.Party) (suppliers.Supplier, bool) {
	changed := false
	set := func(dst *string, v string) { changed = fill(dst, v) || changed }
	set(&s.Name, p.Name())
	set(&s.Email, p.Email)
	set(&s.Phone, p.Phone)
	d := &s.Details
	if d.Address1 == "" && p.Street != "" {
		set(&d.Address1, p.Street)
		set(&d.Address2, p.Street2)
		set(&d.Postcode, p.PostalCode)
		set(&d.City, p.City)
		set(&s.Country, p.Country)
	}
	set(&d.VATNumber, p.VATNumber)
	set(&d.KVKNumber, p.KVKNumber)
	set(&d.IBAN, p.IBAN)
	return s, changed
}
