package documents_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

func TestPaymentValues(t *testing.T) {
	d := payable()
	d.Language, d.Date, d.Unpaid = "nl", d.DueDate, 1025
	d.Recipient.Name = "Beispiel GmbH"

	v := documents.PaymentValues(d)

	assert.Equal(t, map[workflows.Placeholder]string{
		workflows.PAmount: "€ 30,25", workflows.PUnpaid: "€ 10,25", workflows.PDueDate: "11-12-2026", workflows.PInvoiceDate: "11-12-2026",
		workflows.PInvoiceNumber: "2026-0001", workflows.PPaymentReference: "RF31 2026 0001", workflows.PIBAN: "NL91 ABNA 0417 1643 00",
		workflows.PAccountHolder: "Example Shop B.V.", workflows.PCompany: "Example Shop", workflows.PCustomer: "Beispiel GmbH",
		workflows.PCustomerFirstName: "", workflows.POrderNumber: "—",
	}, v)
	for _, p := range workflows.Placeholders {
		assert.Contains(t, v, p, "every placeholder has a value")
	}
}

func TestPaymentValues_draftShowsWhatItHasNot(t *testing.T) {
	d := payable()
	d.Draft, d.Number, d.PaymentReference, d.DueDate, d.Language = true, "", "", nil, "en"

	got := documents.FillPaymentText(d, "Pay {amount} by {due_date}, mentioning {payment_reference} ({invoice_number}).")

	assert.Equal(t, "Pay €30.25 by —, mentioning — (—).", got)
}

func TestFillReminder(t *testing.T) {
	d := payable()
	d.Language, d.Unpaid = "en", 3025

	got := documents.FillReminder(d, "Reminder {reminder_count}: {unpaid} is {days_overdue} days late ({payment_reference}).", 2, 9)

	assert.Equal(t, "Reminder 2: €30.25 is 9 days late (RF31 2026 0001).", got)
	for _, p := range workflows.ReminderPlaceholders {
		assert.NotContains(t, documents.FillReminder(d, "{"+string(p)+"}", 1, 1), "{", p)
	}
}
