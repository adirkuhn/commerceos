package invoices

import (
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotIssued            = errs.New("INVOICE_NOT_ISSUED", "only an issued invoice can take this")
	ErrPaymentZero          = errs.New("INVOICE_PAYMENT_ZERO", "a payment's amount cannot be zero")
	ErrPaymentInFuture      = errs.New("INVOICE_PAYMENT_IN_FUTURE", "a payment cannot be dated in the future")
	ErrPaymentOnCreditNote  = errs.New("INVOICE_PAYMENT_ON_CREDIT_NOTE", "record a refund on the credited invoice")
	ErrPaymentNotFound      = errs.New("INVOICE_PAYMENT_NOT_FOUND", "payment not found")
	ErrCreditOfCreditNote   = errs.New("INVOICE_CREDIT_OF_CREDIT_NOTE", "a credit note cannot be credited")
	ErrNothingToCredit      = errs.New("INVOICE_NOTHING_TO_CREDIT", "this invoice is fully credited")
	ErrCreditNotNegative    = errs.New("INVOICE_CREDIT_NOT_NEGATIVE", "a credit note's total must be below zero")
	ErrCreditExceedsInvoice = errs.New("INVOICE_CREDIT_EXCEEDS_INVOICE", "a credit note cannot credit more than is left on the invoice")
)

// Payment is money received for an invoice; negative when paid back.
type Payment struct {
	ID          string
	InvoiceID   string
	PaidOn      time.Time
	AmountMinor int64
	Note        string
	// BankTransactionID is the bank transaction the payment was matched
	// from (nil for one typed in); BankLink says how: "manual", "auto" or
	// "rule".
	BankTransactionID *string
	BankLink          string
	CreatedAt         time.Time
}

// CreditNoteRef is an issued credit note as seen from the invoice it
// credits.
type CreditNoteRef struct {
	ID         string
	Number     string
	IssueDate  time.Time
	GrossMinor int64
}

// PaymentState is how far an issued invoice is paid.
type PaymentState string

const (
	// StateNone is a draft or a credit note: nothing to pay.
	StateNone    PaymentState = ""
	StateOpen    PaymentState = "open"
	StateOverdue PaymentState = "overdue"
	StatePaid    PaymentState = "paid"
	// StateRefundDue is an invoice paid for more than is owed, as after a
	// credit note.
	StateRefundDue PaymentState = "refund_due"
)

// Settlement is what an invoice came to and what is left of it.
type Settlement struct {
	Gross int64
	// Credited is the sum of its issued credit notes (zero or below).
	Credited int64
	// Paid is received less paid back.
	Paid int64
	// Balance is what the customer still owes; below zero when owed back.
	Balance int64
	State   PaymentState
}

// IsCreditNote reports a credit note: an invoice that credits another.
func (i Invoice) IsCreditNote() bool { return i.CreditsInvoiceID != nil }

// Settlement works out what is left to pay on the day.
func (i Invoice) Settlement(today time.Time) Settlement {
	s := Settlement{Gross: i.Totals().Gross}
	if i.Status != Issued || i.IsCreditNote() {
		return s
	}
	for _, c := range i.CreditNotes {
		s.Credited += c.GrossMinor
	}
	for _, p := range i.Payments {
		s.Paid += p.AmountMinor
	}
	s.Balance = s.Gross + s.Credited - s.Paid
	switch {
	case s.Balance == 0:
		s.State = StatePaid
	case s.Balance < 0:
		s.State = StateRefundDue
	case i.DueDate != nil && dateOf(today).After(*i.DueDate):
		s.State = StateOverdue
	default:
		s.State = StateOpen
	}
	return s
}

// Overdue reports an issued invoice past its due date with money still
// owed.
func (i Invoice) Overdue(today time.Time) bool {
	return i.Settlement(today).State == StateOverdue
}

// NewPayment checks a payment for the invoice: issued, not a credit note,
// not zero and not dated after today.
func (i Invoice) NewPayment(paidOn time.Time, amount int64, note string, today time.Time) (Payment, error) {
	switch {
	case i.Status != Issued:
		return Payment{}, ErrNotIssued
	case i.IsCreditNote():
		return Payment{}, ErrPaymentOnCreditNote
	case amount == 0:
		return Payment{}, ErrPaymentZero
	case dateOf(paidOn).After(dateOf(today)):
		return Payment{}, ErrPaymentInFuture
	}
	return Payment{InvoiceID: i.ID, PaidOn: dateOf(paidOn), AmountMinor: amount, Note: strings.TrimSpace(note)}, nil
}

// CreditNote drafts a credit note for the invoice: the same customer,
// billing details and lines, negated. It can be edited down to credit
// part of the invoice before it is issued.
func (i Invoice) CreditNote() (Invoice, error) {
	switch {
	case i.Status != Issued:
		return Invoice{}, ErrNotIssued
	case i.IsCreditNote():
		return Invoice{}, ErrCreditOfCreditNote
	case i.External:
		return Invoice{}, ErrExternalNotHere
	case i.creditable() <= 0:
		return Invoice{}, ErrNothingToCredit
	}
	id := i.ID
	lines := make([]Line, len(i.Lines))
	for n, l := range i.Lines {
		l.ID, l.QuantityMilli = "", -l.QuantityMilli
		lines[n] = l
	}
	return Invoice{
		TenantID: i.TenantID, Status: Draft, CustomerID: copyID(i.CustomerID), CreditsInvoiceID: &id, CreditsNumber: i.Number,
		BillTo: i.BillTo, Reference: i.Reference, Currency: i.Currency, PricesIncludeTax: i.PricesIncludeTax,
		Language: i.Language, WorkflowID: copyID(i.WorkflowID), LayoutID: copyID(i.LayoutID), SenderIdentityID: copyID(i.SenderIdentityID), Lines: lines,
	}, nil
}

// creditable is what is left to credit on the invoice.
func (i Invoice) creditable() int64 {
	left := i.Totals().Gross
	for _, c := range i.CreditNotes {
		left += c.GrossMinor
	}
	return left
}

// CheckCredit checks a credit note against the invoice it credits: below
// zero, and no more than is left to credit.
func CheckCredit(original, note Invoice) error {
	gross := note.Totals().Gross
	if gross >= 0 {
		return ErrCreditNotNegative
	}
	if -gross > original.creditable() {
		return ErrCreditExceedsInvoice
	}
	return nil
}

func copyID(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}
