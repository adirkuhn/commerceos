package invoices

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrExternalNumberMissing = errs.New("INVOICE_EXTERNAL_NUMBER_MISSING", "an external invoice needs the number it was given")
	ErrExternalNumberTooLong = errs.New("INVOICE_EXTERNAL_NUMBER_TOO_LONG", "an external invoice's number can be at most 50 characters")
	ErrExternalNumberTaken   = errs.New("INVOICE_EXTERNAL_NUMBER_TAKEN", "another external invoice already has this number")
	ErrExternalDueBeforeDate = errs.New("INVOICE_EXTERNAL_DUE_BEFORE_DATE", "the due date cannot be before the invoice date")
	ErrExternalPaid          = errs.New("INVOICE_EXTERNAL_HAS_PAYMENTS", "an external invoice with payments cannot be changed or deleted; delete its payments first")
	ErrNotExternal           = errs.New("INVOICE_NOT_EXTERNAL", "this invoice was made here, not recorded from elsewhere")
	ErrExternalNotHere       = errs.New("INVOICE_EXTERNAL_NOT_HERE", "an external invoice is not printed or sent from here")
	ErrExternalCredited      = errs.New("INVOICE_EXTERNAL_CREDITED", "an external invoice with credit notes cannot be changed or deleted")
	ErrExternalFileType      = errs.New("INVOICE_EXTERNAL_FILE_TYPE", "the original is a PDF, PNG or JPEG file")
	ErrExternalFileTooLarge  = errs.New("INVOICE_EXTERNAL_FILE_TOO_LARGE", "the original can be at most 10 MB")
	ErrExternalNoFile        = errs.New("INVOICE_EXTERNAL_NO_FILE", "no original is attached to this invoice")
)

// MaxExternalFileBytes bounds an external invoice's original.
const MaxExternalFileBytes = 10 << 20

const maxExternalNumber = 50

// ExternalFile is the original of an external invoice, kept in file
// storage.
type ExternalFile struct {
	URL  string
	Name string
}

// RecordExternal records a complete draft as an invoice made elsewhere:
// issued at once, with the number and dates it was given there. Without a
// due date it is due after the payment term.
func (i *Invoice) RecordExternal(number string, date time.Time, due *time.Time) error {
	number = strings.TrimSpace(number)
	switch {
	case number == "":
		return ErrExternalNumberMissing
	case utf8.RuneCountInString(number) > maxExternalNumber:
		return ErrExternalNumberTooLong
	}
	if err := i.complete(); err != nil {
		return err
	}
	issued := dateOf(date)
	dueOn := issued.AddDate(0, 0, i.PaymentTermDays)
	if due != nil {
		dueOn = dateOf(*due)
	}
	if dueOn.Before(issued) {
		return ErrExternalDueBeforeDate
	}
	term := int(dueOn.Sub(issued).Hours() / 24)
	if term > MaxPaymentTermDays {
		return ErrInvalidPaymentTerm
	}
	i.External, i.Status, i.Number = true, Issued, number
	i.IssueDate, i.DueDate, i.PaymentTermDays = &issued, &dueOn, term
	return nil
}

// CanReviseExternal reports whether the invoice may be changed or deleted
// as an external one: only until money is recorded against it or a credit
// note is issued for it.
func (i Invoice) CanReviseExternal() error {
	switch {
	case !i.External:
		return ErrNotExternal
	case len(i.Payments) > 0:
		return ErrExternalPaid
	case len(i.CreditNotes) > 0:
		return ErrExternalCredited
	}
	return nil
}

// CheckExternalFile checks an original's kind (as sniffed from its bytes)
// and size.
func CheckExternalFile(contentType string, size int) error {
	switch strings.TrimSpace(strings.Split(contentType, ";")[0]) {
	case "application/pdf", "image/png", "image/jpeg":
	default:
		return ErrExternalFileType
	}
	if size <= 0 {
		return ErrExternalFileType
	}
	if size > MaxExternalFileBytes {
		return ErrExternalFileTooLarge
	}
	return nil
}
