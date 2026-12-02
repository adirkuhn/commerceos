package invoices

import (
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
)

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
