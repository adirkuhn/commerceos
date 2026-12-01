package scheduler

import (
	"context"
	"log"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type reminderCandidates interface {
	ReminderCandidates(ctx context.Context) ([]invoices.ReminderCandidate, error)
}

type dueReminderSender interface {
	SendDueReminder(ctx context.Context, id string) (*invoices.Reminder, error)
}

// RunInvoiceRemindersUseCase sends, for every shop, the payment reminders
// its late invoices are due today by their workflow's schedule. One that
// fails (no email connection, the mail server) is logged and tried again
// on the next run; a reminder is recorded once sent, so none goes twice
// the same day.
type RunInvoiceRemindersUseCase struct {
	invoices reminderCandidates
	sender   dueReminderSender
}

func NewRunInvoiceRemindersUseCase(invoices reminderCandidates, sender dueReminderSender) *RunInvoiceRemindersUseCase {
	return &RunInvoiceRemindersUseCase{invoices: invoices, sender: sender}
}

func (uc *RunInvoiceRemindersUseCase) Run(ctx context.Context) error {
	list, err := uc.invoices.ReminderCandidates(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if _, err := uc.sender.SendDueReminder(tenant.AsTenant(ctx, c.TenantID), c.InvoiceID); err != nil {
			log.Printf("invoice reminder %s: %v", c.InvoiceID, err)
		}
	}
	return nil
}
