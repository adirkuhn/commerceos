package customers

import "strings"

// DisplayName is how a customer is named in pickers and on documents: a
// company by its company name; otherwise the person's name, else the
// billing company, else the email.
func (c Customer) DisplayName() string {
	if c.NamedByCompany() {
		return strings.TrimSpace(c.CompanyName)
	}
	if name := strings.TrimSpace(strings.TrimSpace(c.FirstName) + " " + strings.TrimSpace(c.LastName)); name != "" {
		return name
	}
	if company := strings.TrimSpace(c.Billing.Company); company != "" {
		return company
	}
	return c.Email
}

// NamedByCompany is whether DisplayName is the customer's company name: a
// company customer with one. Only then does its VAT number belong under
// that name on a document.
func (c Customer) NamedByCompany() bool {
	return c.Type == TypeCompany && strings.TrimSpace(c.CompanyName) != ""
}

// Identifiable is whether there's anything to tell this customer apart by:
// a name, company or email (DisplayName), or a phone number. Email is
// optional -- walk-in and B2B customers often have none.
func (c Customer) Identifiable() bool {
	return strings.TrimSpace(c.DisplayName()) != "" || c.PhoneE164 != "" || strings.TrimSpace(c.Billing.Phone) != ""
}
