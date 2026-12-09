package customers_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/customers"
)

func days(n int) *int { return &n }

func TestInvoicing_Normalized(t *testing.T) {
	in := customers.Invoicing{
		Attention:     "  Accounts payable ",
		ReminderEmail: " pay@example.com ",
		IBAN:          " nl91 abna 0417 1643 00 ",
		Language:      " nl ",
	}

	got := in.Normalized()

	assert.Equal(t, customers.Invoicing{
		Attention: "Accounts payable", ReminderEmail: "pay@example.com",
		IBAN: "NL91ABNA0417164300", Language: "nl",
	}, got)
}

func TestInvoicing_EmptyIsValid(t *testing.T) {
	// Nothing set: invoices go to the billing email, in the shop's
	// language, with the shop's payment term.
	require.NoError(t, customers.Invoicing{}.Validate())
}

func TestInvoicing_Validate(t *testing.T) {
	cases := map[string]struct {
		in   customers.Invoicing
		want error
	}{
		"good":                 {customers.Invoicing{IBAN: "NL91ABNA0417164300", ReminderEmail: "a@example.com", PaymentTermDays: days(30), Language: "en"}, nil},
		"same day":             {customers.Invoicing{PaymentTermDays: days(0)}, nil},
		"bad IBAN":             {customers.Invoicing{IBAN: "NL92ABNA0417164300"}, customers.ErrInvalidIBAN},
		"bad reminder email":   {customers.Invoicing{ReminderEmail: "not an email"}, customers.ErrInvalidReminderEmail},
		"negative term":        {customers.Invoicing{PaymentTermDays: days(-1)}, customers.ErrInvalidPaymentTerm},
		"term over a year":     {customers.Invoicing{PaymentTermDays: days(366)}, customers.ErrInvalidPaymentTerm},
		"unsupported language": {customers.Invoicing{Language: "fr"}, customers.ErrInvalidDocumentLanguage},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := tc.in.Validate()
			if tc.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestCustomerValidate_ChecksInvoicing(t *testing.T) {
	c := customers.Customer{FirstName: "Jan", Invoicing: customers.Invoicing{IBAN: "XX"}}

	assert.ErrorIs(t, c.Validate(), customers.ErrInvalidIBAN)
}
