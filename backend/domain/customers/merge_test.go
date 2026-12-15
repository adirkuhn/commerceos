package customers_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/customers"
)

func TestCustomer_MergedWith_keeps_its_fields_and_fills_the_empty_ones(t *testing.T) {
	woo := int64(12)
	term := 14
	keep := customers.Customer{ID: "k", Type: customers.TypeCompany, CompanyName: "Bakkerij Voorbeeld", Email: "info@bakkerij.nl",
		ClientNumber: "1001", Billing: customers.Address{Address1: "Dorpsstraat 1", City: "Utrecht", Email: "info@bakkerij.nl"}}
	drop := customers.Customer{ID: "d", Type: customers.TypePrivate, CompanyName: "Other", Email: "jan@bakkerij.nl", ClientNumber: "1002",
		VATNumber: "NL123456782B01", WooCustomerID: &woo, PhoneE164: "31612345678",
		Billing:   customers.Address{Address1: "Kerkweg 9", Postcode: "1234AB", City: "Zeist", Phone: "0612345678"},
		Invoicing: customers.Invoicing{IBAN: "NL91ABNA0417164300", PaymentTermDays: &term}}
	got := keep.MergedWith(drop)
	assert.Equal(t, "k", got.ID)
	assert.Equal(t, "Bakkerij Voorbeeld", got.CompanyName)
	assert.Equal(t, customers.TypeCompany, got.Type)
	assert.Equal(t, "info@bakkerij.nl", got.Email)
	assert.Equal(t, "1001", got.ClientNumber)
	assert.Equal(t, "NL123456782B01", got.VATNumber)
	assert.Equal(t, &woo, got.WooCustomerID)
	assert.Equal(t, "31612345678", got.PhoneE164)
	assert.Equal(t, customers.Address{Address1: "Dorpsstraat 1", City: "Utrecht", Email: "info@bakkerij.nl", Phone: "0612345678"}, got.Billing,
		"the address is not mixed with the other's")
	assert.Equal(t, "NL91ABNA0417164300", got.Invoicing.IBAN)
	assert.Equal(t, &term, got.Invoicing.PaymentTermDays)
}

func TestCustomer_MergedWith_takes_the_whole_address_when_it_has_none(t *testing.T) {
	drop := customers.Customer{Billing: customers.Address{Address1: "Kerkweg 9", Postcode: "1234AB", City: "Zeist", Country: "NL"}}
	got := customers.Customer{FirstName: "Jan"}.MergedWith(drop)
	assert.Equal(t, drop.Billing, got.Billing)
	assert.Equal(t, "Jan", got.FirstName)
}
