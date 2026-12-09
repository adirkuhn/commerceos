package customers

import (
	"net/mail"
	"strings"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrInvalidIBAN             = errs.New("CUSTOMER_INVALID_IBAN", "IBAN is not valid")
	ErrInvalidReminderEmail    = errs.New("CUSTOMER_INVALID_REMINDER_EMAIL", "reminder email is not a valid address")
	ErrInvalidPaymentTerm      = errs.New("CUSTOMER_INVALID_PAYMENT_TERM", "payment term is 0 to 365 days")
	ErrInvalidDocumentLanguage = errs.New("CUSTOMER_INVALID_DOCUMENT_LANGUAGE", "document language is en, nl or pt-BR")
	ErrUnknownWorkflow         = errs.New("CUSTOMER_UNKNOWN_WORKFLOW", "the invoice workflow does not exist")
)

// MaxPaymentTermDays bounds a customer's payment term.
const MaxPaymentTermDays = 365

// DocumentLanguages are the languages invoices and quotes can be written in.
var DocumentLanguages = []string{"en", "nl", "pt-BR"}

// Invoicing is how a customer is invoiced. Empty fields fall back: invoices
// go to the billing email, reminders to the invoice address, in the shop's
// language, with the shop's payment term.
type Invoicing struct {
	// Attention is the "attention of" line on invoices.
	Attention string
	// ReminderEmail receives payment reminders instead of the billing email.
	ReminderEmail string
	// IBAN is the customer's own bank account, to recognise their payments.
	IBAN string
	// PaymentTermDays: nil uses the shop's default.
	PaymentTermDays *int
	// Language of documents sent to the customer; "" uses the shop's.
	Language string
	// WorkflowID is the invoice workflow the customer's invoices follow;
	// nil is the shop's default.
	WorkflowID *string
}

// Normalized trims the fields and normalizes the IBAN.
func (i Invoicing) Normalized() Invoicing {
	i.Attention = strings.TrimSpace(i.Attention)
	i.ReminderEmail = strings.TrimSpace(i.ReminderEmail)
	i.IBAN = bank.NormalizeIBAN(strings.TrimSpace(i.IBAN))
	i.Language = strings.TrimSpace(i.Language)
	return i
}

// Validate checks a normalized Invoicing.
func (i Invoicing) Validate() error {
	if i.IBAN != "" && !bank.ValidIBAN(i.IBAN) {
		return ErrInvalidIBAN
	}
	if i.ReminderEmail != "" {
		if a, err := mail.ParseAddress(i.ReminderEmail); err != nil || a.Address != i.ReminderEmail {
			return ErrInvalidReminderEmail
		}
	}
	if d := i.PaymentTermDays; d != nil && (*d < 0 || *d > MaxPaymentTermDays) {
		return ErrInvalidPaymentTerm
	}
	if i.Language != "" && !isDocumentLanguage(i.Language) {
		return ErrInvalidDocumentLanguage
	}
	return nil
}

func isDocumentLanguage(l string) bool {
	for _, d := range DocumentLanguages {
		if d == l {
			return true
		}
	}
	return false
}
