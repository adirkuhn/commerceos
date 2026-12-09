package workflows_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/workflows"
)

func TestFill(t *testing.T) {
	got := workflows.Fill("Pay {amount} by {due_date}, {nope} {customer} {Amount} {iban}", map[workflows.Placeholder]string{
		workflows.PAmount: "€ 30,25", workflows.PDueDate: "11-12-2026", workflows.PCustomer: "Beispiel GmbH",
	})
	assert.Equal(t, "Pay € 30,25 by 11-12-2026, {nope} Beispiel GmbH {Amount} {iban}", got,
		"an unknown name, or a placeholder without a value, stays as typed")
}

func TestUnknown(t *testing.T) {
	assert.Empty(t, workflows.Unknown("Pay {amount} {unpaid} {due_date} {invoice_date} {invoice_number} {payment_reference} {iban} {account_holder} {company} {customer}"))
	assert.Equal(t, []string{"amont", "x"}, workflows.Unknown("{amont} {x} {amont} { amount } {}"))
}
