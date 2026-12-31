package documents

import (
	"strconv"
	"strings"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// notYet stands for a value a draft does not have yet, such as its number.
const notYet = "—"

// PaymentValues are the document's values for a payment text's
// placeholders, written in its language. One it does not have yet (a
// draft's number) reads "—".
func PaymentValues(d Document) map[workflows.Placeholder]string {
	s := d.Sender
	ref := d.PaymentReference
	if invoices.ValidRF(ref) {
		ref = invoices.GroupRF(ref)
	}
	money := func(v int64) string { return Money(v, d.Currency, d.Language) }
	return map[workflows.Placeholder]string{
		workflows.PAmount:            money(d.Gross),
		workflows.PUnpaid:            money(d.Unpaid),
		workflows.PDueDate:           orNotYet(Date(d.DueDate)),
		workflows.PInvoiceDate:       orNotYet(Date(d.Date)),
		workflows.PInvoiceNumber:     orNotYet(d.Number),
		workflows.PPaymentReference:  orNotYet(ref),
		workflows.PIBAN:              orNotYet(s.IBAN),
		workflows.PAccountHolder:     orNotYet(firstText(s.BankAccountName, s.LegalName, s.Name)),
		workflows.PCompany:           orNotYet(s.Name),
		workflows.PCustomer:          orNotYet(d.Recipient.Name),
		workflows.PCustomerFirstName: d.CustomerFirstName,
		workflows.POrderNumber:       orNotYet(d.OrderNumber),
	}
}

// FillPaymentText is text with the document's values in its placeholders.
func FillPaymentText(d Document, text string) string {
	return workflows.Fill(text, PaymentValues(d))
}

// FillReminder is a reminder's subject or text with the document's values
// in its placeholders: the n-th reminder, daysOverdue days late.
func FillReminder(d Document, text string, n, daysOverdue int) string {
	values := PaymentValues(d)
	values[workflows.PReminderCount] = strconv.Itoa(n)
	values[workflows.PDaysOverdue] = strconv.Itoa(daysOverdue)
	return workflows.Fill(text, values)
}

func orNotYet(v string) string {
	if strings.TrimSpace(v) == "" {
		return notYet
	}
	return v
}
