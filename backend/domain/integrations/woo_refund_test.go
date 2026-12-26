package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

func TestWooPaidOnline(t *testing.T) {
	cases := []struct {
		name   string
		method string
		paid   bool
		want   bool
	}{
		{"card through a gateway", "stripe", true, true},
		{"iDEAL through a gateway", "mollie_wc_gateway_ideal", true, true},
		{"bank transfer", "bacs", true, false},
		{"cheque", "cheque", true, false},
		{"cash on delivery", "cod", true, false},
		{"not paid yet", "stripe", false, false},
		{"no payment method (made in the admin)", "", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, integrations.WooPaidOnline(tc.method, tc.paid))
		})
	}
}
