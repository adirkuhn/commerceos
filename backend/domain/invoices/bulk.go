package invoices

import (
	"errors"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// MaxBulk is how many invoices one bulk action handles.
const MaxBulk = 200

var (
	ErrBulkEmpty    = errs.New("INVOICE_BULK_EMPTY", "select at least one invoice")
	ErrBulkTooMany  = errs.New("INVOICE_BULK_TOO_MANY", "at most 200 invoices can be handled at once")
	ErrBulkNoEmail  = errs.New("INVOICE_BULK_NO_EMAIL", "the invoice has no email address to send it to")
	ErrNothingToPay = errs.New("INVOICE_NOTHING_TO_PAY", "the invoice has nothing left to pay")
	ErrBulkNoPDF    = errs.New("INVOICE_BULK_NO_PDF", "none of the selected invoices could be printed")
	// ErrBulkOrderPaymentNotRecorded: see OrderPaymentHeldError.
	ErrBulkOrderPaymentNotRecorded = errs.New("INVOICE_BULK_ORDER_PAYMENT_NOT_RECORDED",
		"the customer paid this order at checkout but its payment is not recorded on the invoice, so it was not sent")
)

// OrderPaymentHeldError is an invoice bulk sending held back: its order
// was paid at checkout but the payment is not recorded on it, so it still
// asks to be paid and would ask the customer to pay again. Reason is why
// the payment is not recorded, as the invoice's sheet says it (the order
// payment state: no_account, not_booked, amounts_differ, ready).
type OrderPaymentHeldError struct {
	Reason string
}

func (e *OrderPaymentHeldError) Error() string {
	return ErrBulkOrderPaymentNotRecorded.Error() + " (" + e.Reason + ")"
}

func (e *OrderPaymentHeldError) Unwrap() error { return ErrBulkOrderPaymentNotRecorded }

// BulkIDs is a selection of invoices to act on: trimmed, each once, in
// the order given, at most MaxBulk.
func BulkIDs(ids []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	switch {
	case len(out) == 0:
		return nil, ErrBulkEmpty
	case len(out) > MaxBulk:
		return nil, ErrBulkTooMany
	}
	return out, nil
}

// BulkOutcome is what a bulk action did with one invoice: done, or why
// not.
type BulkOutcome struct {
	InvoiceID string
	Err       error
}

// OK reports the invoice was handled.
func (o BulkOutcome) OK() bool { return o.Err == nil }

// Code names why the invoice was not handled: its error's code, or
// INTERNAL for an error without one; "" when it was.
func (o BulkOutcome) Code() string {
	if o.Err == nil {
		return ""
	}
	if code, _, ok := errs.CodeOf(o.Err); ok {
		return code
	}
	return "INTERNAL"
}

// Reason says more about why the invoice was not handled, when its error
// does (OrderPaymentHeldError); "" otherwise.
func (o BulkOutcome) Reason() string {
	var held *OrderPaymentHeldError
	if errors.As(o.Err, &held) {
		return held.Reason
	}
	return ""
}

// PayInFull is what is left to pay on an issued invoice on the day, to
// record as paid at once.
func (i Invoice) PayInFull(today time.Time) (int64, error) {
	if i.Status != Issued {
		return 0, ErrNotIssued
	}
	s := i.Settlement(today)
	if i.IsCreditNote() || s.Balance <= 0 {
		return 0, ErrNothingToPay
	}
	return s.Balance, nil
}
