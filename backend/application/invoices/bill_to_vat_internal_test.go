package invoices

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/oms"
)

// A customer's VAT number goes on an invoice only under the customer's
// company name, never under a person's name (#175).

func vatCustomer(typ customersDomain.Type, company, vat string) customersDomain.Customer {
	return customersDomain.Customer{Type: typ, FirstName: "Jane", LastName: "Doe", CompanyName: company, VATNumber: vat}
}

func TestBillToOf_theCustomersVATNumberOnlyUnderItsCompanyName(t *testing.T) {
	for _, typ := range []customersDomain.Type{"", customersDomain.TypePrivate, customersDomain.TypeCompany} {
		for _, company := range []string{"", "Example Shop B.V."} {
			for _, vat := range []string{"", "XX000000001"} {
				t.Run(fmt.Sprintf("type=%q company=%q vat=%q", typ, company, vat), func(t *testing.T) {
					b := billToOf(vatCustomer(typ, company, vat))
					if typ == customersDomain.TypeCompany && company != "" {
						assert.Equal(t, company, b.Name)
						assert.Equal(t, vat, b.VATNumber)
						return
					}
					assert.Equal(t, "Jane Doe", b.Name)
					assert.Empty(t, b.VATNumber, "never a VAT number under a person's name")
				})
			}
		}
	}
}

// billToOfCustomersOrder over (customer company empty/same/other) x (order
// company empty/set) x (customer VAT set/empty), the order giving none:
// the customer's VAT number only when the invoice is named by the
// customer's own company.
func TestBillToOfCustomersOrder_theCustomersVATNumberOnlyUnderItsCompanyName(t *testing.T) {
	for _, company := range []string{"", "Example Shop B.V.", "Example Supplies B.V."} {
		for _, orderCompany := range []string{"", "example shop bv"} {
			for _, vat := range []string{"", "XX000000001"} {
				t.Run(fmt.Sprintf("customer=%q order=%q vat=%q", company, orderCompany, vat), func(t *testing.T) {
					c := vatCustomer(customersDomain.TypeCompany, company, vat)
					o := oms.SalesOrder{Billing: oms.Address{FirstName: "Jane", LastName: "Doe", Company: orderCompany}}
					b := billToOfCustomersOrder(o, c)
					if b.Name == "Jane Doe" {
						assert.Empty(t, b.VATNumber, "never a VAT number under a person's name")
						return
					}
					if company != "" && (orderCompany == "" || company == "Example Shop B.V.") {
						assert.Equal(t, vat, b.VATNumber)
						return
					}
					assert.Empty(t, b.VATNumber, "not the customer's number under another company")
				})
			}
		}
	}
}

// The VAT number the buyer gave on the order is the order's, whatever name.
func TestBillToOfCustomersOrder_theOrdersOwnVATNumber(t *testing.T) {
	c := vatCustomer(customersDomain.TypePrivate, "", "")
	o := oms.SalesOrder{Billing: oms.Address{FirstName: "Jane", LastName: "Doe", VATNumber: "XX000000002"}}
	assert.Equal(t, "XX000000002", billToOfCustomersOrder(o, c).VATNumber)
}
