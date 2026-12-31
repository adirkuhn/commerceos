package documents

//events:delegated application/invoices Service.RecordReminder records invoices.reminder.sent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// sampleReminder is which reminder, how late, the editor's preview shows.
const (
	sampleReminderCount = 1
	sampleDaysOverdue   = 7
)

// SendReminder emails a payment reminder for an overdue invoice by hand,
// with its PDF, whether or not its workflow reminds by itself: to the
// customer's reminder address, else the invoice's billing address, in the
// invoice's language.
func (s *Service) SendReminder(ctx context.Context, id string) (*invoices.Reminder, error) {
	r, err := s.remind(ctx, id, true)
	if err != nil {
		return nil, fmt.Errorf("sendReminder: %w", err)
	}
	return r, nil
}

// SendDueReminder emails the reminder an invoice is due today by its
// workflow's schedule; nil when it is due none.
func (s *Service) SendDueReminder(ctx context.Context, id string) (*invoices.Reminder, error) {
	r, err := s.remind(ctx, id, false)
	if err != nil {
		return nil, fmt.Errorf("sendDueReminder: %w", err)
	}
	return r, nil
}

// SampleReminderText is a reminder's subject or text filled in with a
// made-up invoice of the shop's, in lang: the workflow editor's preview.
func (s *Service) SampleReminderText(ctx context.Context, text, lang string) (string, error) {
	company, err := s.d.Company.Execute(ctx)
	if err != nil {
		return "", fmt.Errorf("sampleReminderText: %w", err)
	}
	shop, err := s.d.Shop.Execute(ctx)
	if err != nil {
		return "", fmt.Errorf("sampleReminderText: %w", err)
	}
	d := sample(layouts.KindInvoice, documents.SenderFrom(*company), lang, shop.DefaultCurrency)
	return documents.FillReminder(d, text, sampleReminderCount, sampleDaysOverdue), nil
}

func (s *Service) remind(ctx context.Context, id string, manual bool) (*invoices.Reminder, error) {
	inv, err := s.d.Invoices.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	shop, err := s.shopDay(ctx)
	if err != nil {
		return nil, err
	}
	today := shop.Today(s.now())
	if err := inv.CanRemind(today); err != nil {
		if manual {
			return nil, err
		}
		return nil, nil
	}
	// The customer paid at checkout; only the books miss its payment
	// (an unmapped method): nothing to remind them of.
	if s.d.PaidAtCheckout != nil {
		paid, err := s.d.PaidAtCheckout.PaidAtCheckout(ctx, id)
		switch {
		case err != nil:
			return nil, err
		case paid && manual:
			return nil, invoices.ErrPaidAtCheckout
		case paid:
			return nil, nil
		}
	}
	sent, err := s.d.Reminders.Reminders(ctx, id)
	if err != nil {
		return nil, err
	}
	sent = onShopDays(sent, shop.ReportingLocation())
	w, err := s.workflow(ctx, inv.WorkflowID)
	if err != nil {
		return nil, err
	}
	to, err := s.reminderAddress(ctx, *inv)
	if err != nil {
		return nil, err
	}
	switch {
	case manual && to == "":
		return nil, invoices.ErrNoReminderEmail
	case !manual && (!w.Reminders.On || !inv.ReminderDue(today, w.Reminders.ReminderSchedule, sent, to)):
		return nil, nil
	}
	d, err := s.invoiceAsPrinted(ctx, *inv, w)
	if err != nil {
		return nil, err
	}
	s.withOrderDiscount(ctx, &d, *inv)
	if _, err := s.withPaymentText(ctx, &d, *inv, w); err != nil {
		return nil, err
	}
	n, late := invoices.NextReminder(sent), inv.DaysOverdue(today)
	msg, err := s.reminderMessage(ctx, d, w, to, n, late)
	if err != nil {
		return nil, err
	}
	kept := keptAs{source: mcDomain.SentEmailSourcePaymentReminder, salesOrderID: deref(inv.SalesOrderID), customerID: deref(inv.CustomerID)}
	if !manual {
		// Sent by itself: once per reminder, even when the run is cut
		// off between sending and recording it.
		kept.dedupeKey = fmt.Sprintf("reminder:%s:%d", id, n)
	}
	if err := s.send(ctx, d, msg, kept); err != nil {
		if errors.Is(err, mcDomain.ErrSentEmailDuplicate) {
			return nil, nil
		}
		return nil, err
	}
	r := &invoices.Reminder{InvoiceID: id, Number: n, SentAt: s.now(), Manual: manual}
	if err := s.d.Reminders.RecordReminder(ctx, r); err != nil {
		return nil, fmt.Errorf("sent, not recorded: %w", err)
	}
	return r, nil
}

// reminderAddress is where an invoice's reminder goes: its customer's
// reminder address, else the address the invoice was billed to; "" when
// there is none.
func (s *Service) reminderAddress(ctx context.Context, inv invoices.Invoice) (string, error) {
	if inv.CustomerID != nil && s.d.Customers != nil {
		c, err := s.d.Customers.Execute(ctx, *inv.CustomerID)
		if err != nil && !errors.Is(err, customersDomain.ErrCustomerNotFound) {
			return "", err
		}
		if c != nil && strings.TrimSpace(c.Invoicing.ReminderEmail) != "" {
			return strings.TrimSpace(c.Invoicing.ReminderEmail), nil
		}
	}
	return strings.TrimSpace(inv.BillTo.Email), nil
}

// shopDay is the shop's settings for working out its own day; a shop
// without settings counts in UTC.
func (s *Service) shopDay(ctx context.Context) (settingsDomain.TenantSettings, error) {
	if s.d.Shop == nil {
		return settingsDomain.TenantSettings{}, nil
	}
	ts, err := s.d.Shop.Execute(ctx)
	if err != nil {
		return settingsDomain.TenantSettings{}, err
	}
	if ts == nil {
		return settingsDomain.TenantSettings{}, nil
	}
	return *ts, nil
}

// onShopDays is sent with each reminder's moment in the shop's timezone,
// so "sent today" compares shop days, not UTC ones.
func onShopDays(sent []invoices.Reminder, loc *time.Location) []invoices.Reminder {
	out := make([]invoices.Reminder, len(sent))
	for i, r := range sent {
		r.SentAt = r.SentAt.In(loc)
		out[i] = r
	}
	return out
}

// reminderMessage is the n-th reminder of d, late days overdue: the
// workflow's own text in d's language when it wrote one, else the Message
// Center's template (#409), both in the shop's look. Without Emails, the
// workflow's plain text as before.
func (s *Service) reminderMessage(ctx context.Context, d documents.Document, w workflows.Workflow, to string, n, late int) (messaging.Message, error) {
	subject, body, own := w.OwnReminderFor(d.Language)
	if own || s.d.Emails == nil {
		if !own {
			subject, body = w.ReminderSubject(d.Language), w.ReminderBody(d.Language)
		}
		subject, body = documents.FillReminder(d, subject, n, late), documents.FillReminder(d, body, n, late)
		msg, err := checkSend(SendInput{To: to, Subject: subject, Message: body})
		if err != nil || s.d.Emails == nil {
			return msg, err
		}
		e, err := s.d.Emails.Written(ctx, subject, body)
		if err != nil {
			return msg, err
		}
		msg.HTMLBody, msg.Body = e.HTML, e.Text
		return msg, nil
	}
	values := documents.EmailValues(d)
	values["reminder_count"], values["days_overdue"] = n, late
	e, err := s.d.Emails.Template(ctx, mcDomain.DefaultInvoiceReminder, locale.Locale(d.Language), values)
	if err != nil {
		return messaging.Message{}, err
	}
	msg, err := checkSend(SendInput{To: to, Subject: e.Subject, Message: e.Text})
	if err != nil {
		return msg, err
	}
	msg.HTMLBody, msg.Body = e.HTML, e.Text
	return msg, nil
}
