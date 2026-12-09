package invoices_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

func TestRFReference(t *testing.T) {
	cases := map[string]string{
		// ISO 11649's own example.
		"539007547034": "RF18539007547034",
		"2026-0001":    "RF3120260001",
		"inv 2026/17":  "RF43INV202617",
	}
	for number, want := range cases {
		got, ok := invoices.RFReference(number)
		assert.True(t, ok, number)
		assert.Equal(t, want, got, number)
		assert.True(t, invoices.ValidRF(got), got)
	}
}

func TestRFReference_NotForEveryNumber(t *testing.T) {
	for _, number := range []string{"", " -/ ", "1234567890123456789012", "ÅB-1"} {
		_, ok := invoices.RFReference(number)
		assert.False(t, ok, number)
	}
}

func TestValidRF(t *testing.T) {
	assert.True(t, invoices.ValidRF("RF18 5390 0754 7034"))
	assert.False(t, invoices.ValidRF("RF19539007547034"))
	assert.False(t, invoices.ValidRF("XX18539007547034"))
	assert.False(t, invoices.ValidRF("RF18"))
}

func TestGroupRF(t *testing.T) {
	assert.Equal(t, "RF18 5390 0754 7034", invoices.GroupRF("RF18539007547034"))
	assert.Equal(t, "RF31 2026 0001", invoices.GroupRF("RF3120260001"))
}

func TestPaymentReference(t *testing.T) {
	inv := issued()
	ref, _ := invoices.RFReference(inv.Number)
	assert.Equal(t, ref, inv.PaymentReference())

	assert.Empty(t, draft(line("a", 1000, 100, 0)).PaymentReference(), "a draft has no number yet")

	odd := issued()
	odd.Number = "1234567890123456789012"
	assert.Equal(t, odd.Number, odd.PaymentReference(), "the number itself when it cannot be an RF reference")
}
