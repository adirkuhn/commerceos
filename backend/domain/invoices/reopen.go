package invoices

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/periods"
)

// Reopening an issued invoice (#281): one issued by mistake and seen by
// nobody yet goes back to a draft to be fixed, instead of a credit note
// and a new invoice under a new number. It stays a draft that keeps its
// number: issuing it again reuses that number, so the series has no gap
// and the number counter is never put back (a later invoice may already
// have the next one).
var (
	ErrReopenExternal = errs.New("INVOICE_REOPEN_EXTERNAL",
		"an invoice recorded from elsewhere is changed with Edit external invoice, not reopened; make a credit note to cancel it")
	ErrReopenOrder = errs.New("INVOICE_REOPEN_ORDER",
		"an invoice made from a sales order is made and repaired from its order; change the order, or make a credit note")
	ErrReopenSent = errs.New("INVOICE_REOPEN_SENT",
		"this invoice has been sent (or an email or reminder of it planned), so it stays as sent; make a credit note and a new invoice instead")
	ErrReopenPaid = errs.New("INVOICE_REOPEN_PAID",
		"this invoice has payments; remove its payments first, or make a credit note")
	ErrReopenCredited = errs.New("INVOICE_REOPEN_CREDITED",
		"a credit note credits this invoice, so it stays as issued; make another credit note to correct it further")
	ErrReopenPeriodLocked = errs.New("INVOICE_REOPEN_PERIOD_LOCKED",
		"this invoice is dated in a filed VAT period or a closed year; make a credit note in an open period instead")
	// ErrNumberKeptDate: a reopened draft is issued again on its date, so
	// its number stays in order with the invoices around it.
	ErrNumberKeptDate = errs.New("INVOICE_NUMBER_KEPT_DATE",
		"a reopened invoice keeps the issue date its number was given on; to date it otherwise, issue it again and make a credit note and a new invoice")
	// ErrNumberKeptWorkflow: a reopened draft's number is of its
	// workflow's series, so it stays in that workflow until issued again.
	ErrNumberKeptWorkflow = errs.New("INVOICE_NUMBER_KEPT_WORKFLOW",
		"a reopened invoice keeps the workflow its number was given in; issue it again, then move it to another workflow")
	// ErrNumberKept: a draft that keeps the number it was issued with is
	// never deleted (nor merged away): that would leave a gap in the series.
	ErrNumberKept = errs.New("INVOICE_NUMBER_KEPT",
		"this draft keeps the number it was issued with, so it cannot be deleted; issue it again, then make a credit note if it is not wanted")
)

// ReopenFacts is what deciding a reopen needs besides the invoice: how
// many sends it has (sent, planned, failed or cancelled: an email of it
// may have gone out) and how many credit notes, drafts included, credit it.
type ReopenFacts struct {
	Sends       int
	CreditNotes int
}

// CheckReopen allows taking an issued invoice back to a draft: made here
// (not recorded from elsewhere) and not from a sales order, never sent,
// unpaid, not credited, dated after the filed VAT periods and closed
// years. Each refusal says what to do instead.
func CheckReopen(inv Invoice, f ReopenFacts, lock periods.Lock) error {
	switch {
	case inv.Status != Issued:
		return ErrNotIssued
	case inv.External:
		return ErrReopenExternal
	case inv.SalesOrderID != nil:
		return ErrReopenOrder
	case inv.SentAt != nil || f.Sends > 0 || inv.RemindersSent > 0:
		return ErrReopenSent
	case len(inv.CreditNotes) > 0 || f.CreditNotes > 0:
		return ErrReopenCredited
	case len(inv.Payments) > 0:
		return ErrReopenPaid
	}
	// Only what a filed return or a closed year counted locks it; before
	// the books start nothing of it is booked.
	filed := periods.Lock{YearsTo: lock.YearsTo, VATTo: lock.VATTo}
	if inv.IssueDate == nil || filed.Locked(*inv.IssueDate) {
		return ErrReopenPeriodLocked
	}
	return nil
}

// Reopen takes an issued invoice (CheckReopen) back to a draft that keeps
// its number and issue date. Its due date and payment text are worked out
// again when it is issued again.
func (i *Invoice) Reopen(now time.Time) {
	i.Status, i.DueDate, i.PaymentText, i.UpdatedAt = Draft, nil, "", now
}

// NumberKept: a draft reopened from issued, which keeps its number for
// when it is issued again.
func (i Invoice) NumberKept() bool { return i.Status == Draft && i.Number != "" }

// KeepNumbered holds a reopened draft, saved again as next, to what its
// number was given with: the issue date prev had (none typed keeps it,
// another day is refused) and its workflow, whose series it is in.
func KeepNumbered(prev Invoice, next *Invoice) error {
	if !prev.NumberKept() {
		return nil
	}
	if !sameID(prev.WorkflowID, next.WorkflowID) {
		return ErrNumberKeptWorkflow
	}
	if prev.IssueDate == nil {
		return nil
	}
	if next.IssueDate == nil {
		d := *prev.IssueDate
		next.IssueDate = &d
		return nil
	}
	if !dateOf(*next.IssueDate).Equal(dateOf(*prev.IssueDate)) {
		return ErrNumberKeptDate
	}
	return nil
}
