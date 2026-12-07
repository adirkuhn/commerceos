package mbimporttargets

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/suppliers"
)

var contact = mbimport.Party{CompanyName: "Example Bakery B.V.", Email: "info@example.com", Phone: "+31 20 123 4567",
	VATNumber: "NL123456782B01", KVKNumber: "12345678", IBAN: "NL91ABNA0417164300",
	Street: "Voorbeeldstraat 1", PostalCode: "1000 AA", City: "Amsterdam", Country: "NL"}

func TestFillCustomer_fills_only_what_is_empty(t *testing.T) {
	here := customers.Customer{ID: "c-1", Type: customers.TypeCompany, CompanyName: "Example Bakery", Email: "orders@example.com",
		Billing:   customers.Address{Address1: "Other street 2", City: "Utrecht"},
		Invoicing: customers.Invoicing{Language: "nl"}}
	got, changed := fillCustomer(here, contact)
	assert.True(t, changed)
	assert.Equal(t, "Example Bakery", got.CompanyName, "never overwritten")
	assert.Equal(t, "orders@example.com", got.Email, "never overwritten")
	assert.Equal(t, "NL123456782B01", got.VATNumber)
	assert.Equal(t, "12345678", got.KVKNumber)
	assert.Equal(t, "+31 20 123 4567", got.Billing.Phone)
	assert.Equal(t, "Other street 2", got.Billing.Address1)
	assert.Equal(t, "", got.Billing.Postcode, "an address is never mixed with another")
	assert.Equal(t, "Utrecht", got.Billing.City)
	assert.Equal(t, "NL91ABNA0417164300", got.Invoicing.IBAN)
	assert.Equal(t, "nl", got.Invoicing.Language)
}

func TestFillCustomer_takes_the_whole_address_when_there_is_none(t *testing.T) {
	got, _ := fillCustomer(customers.Customer{Billing: customers.Address{Country: "NL"}}, contact)
	assert.Equal(t, customers.TypeCompany, got.Type)
	assert.Equal(t, customers.Address{Company: "Example Bakery B.V.", Address1: "Voorbeeldstraat 1", City: "Amsterdam",
		Postcode: "1000 AA", Country: "NL", Email: "info@example.com", Phone: "+31 20 123 4567"}, got.Billing)
}

func TestFillCustomer_nothing_new(t *testing.T) {
	full, _ := fillCustomer(customers.Customer{}, contact)
	_, changed := fillCustomer(full, contact)
	assert.False(t, changed)
}

func TestFillSupplier_fills_only_what_is_empty(t *testing.T) {
	here := suppliers.Supplier{Name: "Example Bakery", Phone: "020 999 9999", Details: suppliers.Details{IBAN: "NL02ABNA0123456789"}}
	got, changed := fillSupplier(here, contact)
	assert.True(t, changed)
	assert.Equal(t, "Example Bakery", got.Name)
	assert.Equal(t, "020 999 9999", got.Phone)
	assert.Equal(t, "info@example.com", got.Email)
	assert.Equal(t, "NL02ABNA0123456789", got.Details.IBAN)
	assert.Equal(t, "Voorbeeldstraat 1", got.Details.Address1)
	assert.Equal(t, "NL", got.Country)
	assert.Equal(t, "NL123456782B01", got.Details.VATNumber)
}
