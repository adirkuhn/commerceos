package invoices

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrNotOverdue      = errs.New("INVOICE_NOT_OVERDUE", "only an invoice past its due date with money still owed gets a reminder")
	ErrNoReminderEmail = errs.New("INVOICE_NO_REMINDER_EMAIL", "there is no email address to send the reminder to; add one to the customer")
	// ErrPaidAtCheckout: the customer paid the invoice's order at
	// checkout; only its payment is missing from the books.
	ErrPaidAtCheckout = errs.New("INVOICE_PAID_AT_CHECKOUT", "the customer paid this order at checkout; record its payment instead of sending a reminder")
)

// Reminder is a payment reminder sent for an invoice: the Number-th, by
// hand (Manual) or by its workflow's schedule.
type Reminder struct {
	ID        string
	TenantID  string
	InvoiceID string
	Number    int
	SentAt    time.Time
	Manual    bool
}

// ReminderSchedule is when an overdue invoice is reminded by itself: the
// first FirstAfterDays after its due date, then every RepeatDays, Max in
// all.
type ReminderSchedule struct {
	FirstAfterDays int
	RepeatDays     int
	Max            int
}

// ReminderCandidate is an invoice the reminder run looks at, of any shop.
type ReminderCandidate struct {
	TenantID  string
	InvoiceID string
}

// ReminderRepository keeps the reminders sent, scoped to the tenant in ctx
// by RLS.
type ReminderRepository interface {
	// List is the invoice's reminders, oldest first.
	List(ctx context.Context, invoiceID string) ([]Reminder, error)
	// Create stores a sent reminder; ID is assigned.
	Create(ctx context.Context, r *Reminder) error
	// Candidates lists, across every shop (ctx bypasses RLS), the shop's
	// own issued invoices past their due date on today whose workflow
	// sends reminders by itself and has not sent them all.
	Candidates(ctx context.Context, today time.Time) ([]ReminderCandidate, error)
}

// CanRemind reports whether a reminder may be sent for the invoice today:
// one of the shop's own, past its due date with money still owed.
func (i Invoice) CanRemind(today time.Time) error {
	if i.External {
		return ErrExternalNotHere
	}
	if !i.Overdue(today) {
		return ErrNotOverdue
	}
	return nil
}

// ReminderDue reports whether the invoice is due a reminder by itself
// today, on schedule s, after the reminders sent (by hand too), to be
// sent to to.
func (i Invoice) ReminderDue(today time.Time, s ReminderSchedule, sent []Reminder, to string) bool {
	if i.CanRemind(today) != nil || strings.TrimSpace(to) == "" || len(sent) >= s.Max {
		return false
	}
	today = dateOf(today)
	if len(sent) == 0 {
		return !today.Before(i.DueDate.AddDate(0, 0, s.FirstAfterDays))
	}
	last := dateOf(sent[len(sent)-1].SentAt)
	for _, r := range sent {
		if d := dateOf(r.SentAt); d.After(last) {
			last = d
		}
	}
	return !today.Before(last.AddDate(0, 0, s.RepeatDays))
}

// DaysOverdue is how many days past its due date the invoice is today; 0
// when it is not due yet or has no due date.
func (i Invoice) DaysOverdue(today time.Time) int {
	if i.DueDate == nil {
		return 0
	}
	days := int(dateOf(today).Sub(*i.DueDate).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

// NextReminder is the number the next reminder gets.
func NextReminder(sent []Reminder) int { return len(sent) + 1 }
