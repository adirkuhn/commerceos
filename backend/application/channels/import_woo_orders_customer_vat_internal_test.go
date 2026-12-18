package channels

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// takesOrderVATNumber over (customer company empty/same/other) x (order
// company empty/set) x (order VAT set/empty): only the customer that is
// the order's billing company takes the order's VAT number.
func TestTakesOrderVATNumber(t *testing.T) {
	for _, customerCompany := range []string{"", "Example Shop B.V.", "Example Supplies B.V."} {
		for _, orderCompany := range []string{"", "example shop bv"} {
			for _, vat := range []string{"", "XX000000001"} {
				t.Run(fmt.Sprintf("customer=%q order=%q vat=%q", customerCompany, orderCompany, vat), func(t *testing.T) {
					c := customersDomain.Customer{FirstName: "Jane", LastName: "Doe", CompanyName: customerCompany}
					billing := omsDomain.Address{Company: orderCompany, VATNumber: vat}
					want := vat != "" && orderCompany != "" && customerCompany == "Example Shop B.V."
					assert.Equal(t, want, takesOrderVATNumber(c, billing))
				})
			}
		}
	}
}

func TestTakesOrderVATNumber_neverReplacesTheCustomersOwn(t *testing.T) {
	c := customersDomain.Customer{CompanyName: "Example Shop B.V.", VATNumber: "XX000000009"}
	assert.False(t, takesOrderVATNumber(c, omsDomain.Address{Company: "Example Shop B.V.", VATNumber: "XX000000001"}))
}
