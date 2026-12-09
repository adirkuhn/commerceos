package invoices

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WithReminders keeps the payment reminders sent for invoices.
func (s *Service) WithReminders(r invoices.ReminderRepository) *Service {
	s.reminders = r
	return s
}

// Reminders is the payment reminders sent for an invoice, oldest first.
func (s *Service) Reminders(ctx context.Context, invoiceID string) ([]invoices.Reminder, error) {
	var out []invoices.Reminder
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		if _, err := s.repo.Get(ctx, invoiceID); err != nil {
			return err
		}
		var err error
		out, err = s.reminders.List(ctx, invoiceID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("invoiceReminders: %w", err)
	}
	return out, nil
}

// RecordReminder keeps a reminder that was sent for an invoice of the shop
// in ctx, and announces it (without whom it went to).
func (s *Service) RecordReminder(ctx context.Context, r *invoices.Reminder) error {
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		inv, err := s.repo.Get(ctx, r.InvoiceID)
		if err != nil {
			return err
		}
		r.TenantID = tenant.IDFromContext(ctx)
		if err := s.reminders.Create(ctx, r); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.outbox, events.InvoiceReminderSent, inv.ID,
			eventrecord.Data{"invoice_number": inv.Number, "reminder": r.Number, "manual": r.Manual})
	})
	if err != nil {
		return fmt.Errorf("recordReminder: %w", err)
	}
	return nil
}

// ReminderCandidates is, across every shop, the invoices that may be due
// a reminder by their workflow's schedule today. It looks a day past the
// UTC date, so a shop already on tomorrow is listed too; whether one is
// really due is then decided on that shop's own day.
func (s *Service) ReminderCandidates(ctx context.Context) ([]invoices.ReminderCandidate, error) {
	var out []invoices.ReminderCandidate
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), s.db, func(ctx context.Context) error {
		var err error
		out, err = s.reminders.Candidates(ctx, dateOnly(s.now()).AddDate(0, 0, 1))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reminderCandidates: %w", err)
	}
	return out, nil
}
