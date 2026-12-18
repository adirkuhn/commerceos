package customers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFillCompanyNameFromBilling(t *testing.T) {
	cases := []struct {
		name       string
		in         Customer
		wantName   string
		wantFilled bool
	}{
		{"no company name, billing company", Customer{Billing: Address{Company: " Example BV "}}, "Example BV", true},
		{"own company name is kept", Customer{CompanyName: "Example Holding", Billing: Address{Company: "Example BV"}}, "Example Holding", false},
		{"no billing company", Customer{Billing: Address{Company: "  "}}, "", false},
		{"a blank company name counts as none", Customer{CompanyName: " ", Billing: Address{Company: "Example BV"}}, "Example BV", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.in
			before := c.Type
			assert.Equal(t, tc.wantFilled, c.FillCompanyNameFromBilling())
			assert.Equal(t, tc.wantName, c.CompanyName)
			assert.Equal(t, before, c.Type, "the type never changes")
		})
	}
}
