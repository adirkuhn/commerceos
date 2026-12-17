package documents_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// reminderBook keeps reminders in memory.
type reminderBook struct {
	sent     map[string][]invoices.Reminder
	recorded []invoices.Reminder
}

func (b *reminderBook) Reminders(_ context.Context, id string) ([]invoices.Reminder, error) {
	return b.sent[id], nil
}

func (b *reminderBook) RecordReminder(_ context.Context, r *invoices.Reminder) error {
	b.recorded = append(b.recorded, *r)
	b.sent[r.InvoiceID] = append(b.sent[r.InvoiceID], *r)
	return nil
}

var (
	dueOn   = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	tenDays = dueOn.AddDate(0, 0, 10).Add(8 * time.Hour)
	weekly  = workflows.Workflow{ID: "wf-1", Name: "Weekly", IsDefault: true,
		Reminders:        workflows.Reminders{On: true, ReminderSchedule: invoices.ReminderSchedule{FirstAfterDays: 7, RepeatDays: 7, Max: 2}},
		ReminderSubjects: map[string]string{"nl": "Herinnering {reminder_count} voor {invoice_number}"},
		ReminderBodies:   map[string]string{"nl": "Nog {unpaid} open, {days_overdue} dagen te laat.\n\nKenmerk {payment_reference}"}}
)

func late(customerID *string) *invoices.Invoice {
	issued := dueOn.AddDate(0, 0, -14)
	return &invoices.Invoice{ID: "inv-late", Number: "2026-0009", Status: invoices.Issued, Language: "nl", IssueDate: &issued, DueDate: &dueOn,
		Currency: "EUR", CustomerID: customerID, BillTo: invoices.BillTo{Name: "Jan Voorbeeld", Email: "billing@example.com"},
		Lines: []invoices.Line{{Description: "Koffie", QuantityMilli: 1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}}
}

func reminding(t *testing.T, inv *invoices.Invoice, w workflows.Workflow, book *reminderBook, now time.Time, more ...func(*appdocuments.Deps)) fixture {
	return setup(t, append([]func(*appdocuments.Deps){func(d *appdocuments.Deps) {
		d.Invoices = stubInvoices{inv.ID: inv}
		d.Workflows = stubWorkflows{w}
		d.Reminders = book
		d.Now = func() time.Time { return now }
	}}, more...)...)
}

func TestSendDueReminder_byTheWorkflowsSchedule(t *testing.T) {
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	f := reminding(t, late(nil), weekly, book, tenDays)

	r, err := f.svc.SendDueReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	require.NotNil(t, r)
	assert.Equal(t, invoices.Reminder{InvoiceID: "inv-late", Number: 1, SentAt: tenDays, Manual: false}, *r)
	require.Len(t, f.mail.sent, 1)
	m := f.mail.sent[0]
	assert.Equal(t, "billing@example.com", m.To)
	assert.Equal(t, "Herinnering 1 voor 2026-0009", m.Subject)
	assert.Equal(t, "<p>Nog € 12,10 open, 10 dagen te laat.</p><p>Kenmerk RF09 2026 0009</p>", m.HTMLBody)
	require.Len(t, m.Attachments, 1, "the invoice's PDF goes with it")
	assert.Equal(t, "invoice-2026-0009.pdf", m.Attachments[0].Filename)
	assert.Len(t, book.recorded, 1)

	again, err := f.svc.SendDueReminder(context.Background(), "inv-late")
	require.NoError(t, err)
	assert.Nil(t, again, "not twice the same day")
	assert.Len(t, f.mail.sent, 1)
}

func TestSendDueReminder_notDue(t *testing.T) {
	off := weekly
	off.Reminders.On = false
	paid := late(nil)
	paid.Payments = []invoices.Payment{{AmountMinor: 1210}}
	noEmail := late(nil)
	noEmail.BillTo.Email = ""
	cases := map[string]struct {
		inv *invoices.Invoice
		w   workflows.Workflow
		now time.Time
	}{
		"switched off":   {late(nil), off, tenDays},
		"too early":      {late(nil), weekly, dueOn.AddDate(0, 0, 6)},
		"paid":           {paid, weekly, tenDays},
		"nobody to mail": {noEmail, weekly, tenDays},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			book := &reminderBook{sent: map[string][]invoices.Reminder{}}
			f := reminding(t, tc.inv, tc.w, book, tc.now)

			r, err := f.svc.SendDueReminder(context.Background(), tc.inv.ID)

			require.NoError(t, err)
			assert.Nil(t, r)
			assert.Empty(t, f.mail.sent)
			assert.Empty(t, book.recorded)
		})
	}
}

func TestSendReminder_byHand(t *testing.T) {
	off := weekly
	off.Reminders.On = false
	book := &reminderBook{sent: map[string][]invoices.Reminder{"inv-late": {{Number: 1, SentAt: tenDays}}}}
	inv := late(ptr("c-1"))
	f := reminding(t, inv, off, book, tenDays, func(d *appdocuments.Deps) {
		d.Customers = stubCustomers{"c-1": {ID: "c-1", Invoicing: customersDomain.Invoicing{ReminderEmail: "accounts@example.com"}}}
	})

	r, err := f.svc.SendReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	assert.Equal(t, 2, r.Number, "numbered after those sent")
	assert.True(t, r.Manual)
	require.Len(t, f.mail.sent, 1)
	assert.Equal(t, "accounts@example.com", f.mail.sent[0].To, "the customer's reminder address first")
	assert.Equal(t, "Herinnering 2 voor 2026-0009", f.mail.sent[0].Subject, "switched off: by hand still works")
}

func TestSendReminder_refused(t *testing.T) {
	notLate := late(nil)
	notLate.DueDate = &tenDays
	noEmail := late(nil)
	noEmail.BillTo.Email = ""
	cases := map[string]struct {
		inv  *invoices.Invoice
		want error
	}{
		"not overdue": {notLate, invoices.ErrNotOverdue},
		"no address":  {noEmail, invoices.ErrNoReminderEmail},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := reminding(t, tc.inv, weekly, &reminderBook{sent: map[string][]invoices.Reminder{}}, tenDays)

			_, err := f.svc.SendReminder(context.Background(), tc.inv.ID)

			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, f.mail.sent)
		})
	}
}

func TestSendReminder_standardTextInTheInvoicesLanguage(t *testing.T) {
	inv := late(nil)
	inv.Language = "en"
	f := reminding(t, inv, workflows.Standard("t-1"), &reminderBook{sent: map[string][]invoices.Reminder{}}, tenDays)

	_, err := f.svc.SendReminder(context.Background(), inv.ID)

	require.NoError(t, err)
	assert.Equal(t, "Reminder: invoice 2026-0009 is still open", f.mail.sent[0].Subject)
	assert.Contains(t, f.mail.sent[0].HTMLBody, "RF09 2026 0009")
}

func TestSampleReminderText(t *testing.T) {
	f := setup(t)

	got, err := f.svc.SampleReminderText(context.Background(), "Herinnering {reminder_count}, {days_overdue} dagen", "nl")

	require.NoError(t, err)
	assert.Equal(t, "Herinnering 1, 7 dagen", got)
}

// zonedShop is a shop in timezone tz.
type zonedShop string

func (z zonedShop) Execute(context.Context) (*settings.TenantSettings, error) {
	return &settings.TenantSettings{Language: locale.Locale("nl"), DefaultCurrency: "EUR", Timezone: string(z)}, nil
}

func TestSendDueReminder_onTheShopsDay(t *testing.T) {
	// 12:00 UTC on 7 Nov is already 8 Nov in Auckland: the first
	// reminder (7 days after 1 Nov) is due there, though not in UTC.
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	f := reminding(t, late(nil), weekly, book, now, func(d *appdocuments.Deps) { d.Shop = zonedShop("Pacific/Auckland") })

	r, err := f.svc.SendDueReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	require.NotNil(t, r)
	assert.Contains(t, f.mail.sent[0].HTMLBody, "7 dagen te laat", "days late count on the shop's day")
}

func TestSendDueReminder_notTwiceOnTheShopsDay(t *testing.T) {
	// The last reminder went at 00:30 Amsterdam time on 8 Nov (23:30 UTC
	// on 7 Nov); at noon on 8 Nov it is still the same shop day.
	daily := weekly
	daily.Reminders.ReminderSchedule = invoices.ReminderSchedule{FirstAfterDays: 1, RepeatDays: 1, Max: 5}
	book := &reminderBook{sent: map[string][]invoices.Reminder{"inv-late": {
		{InvoiceID: "inv-late", Number: 1, SentAt: time.Date(2026, 11, 7, 23, 30, 0, 0, time.UTC)}}}}
	f := reminding(t, late(nil), daily, book, time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC),
		func(d *appdocuments.Deps) { d.Shop = zonedShop("Europe/Amsterdam") })

	r, err := f.svc.SendDueReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	assert.Nil(t, r)
	assert.Empty(t, f.mail.sent)
}

// checkoutPayments says which invoices' orders were paid at checkout
// with their payment not recorded.
type checkoutPayments map[string]bool

func (c checkoutPayments) PaidAtCheckout(_ context.Context, id string) (bool, error) {
	return c[id], nil
}

// An invoice whose order the customer paid at checkout gets no reminder,
// though its payment is not in the books (an unmapped method): the
// customer paid, only the books miss it.
func TestSendDueReminder_notForAnOrderPaidAtCheckout(t *testing.T) {
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	f := reminding(t, late(nil), weekly, book, tenDays, func(d *appdocuments.Deps) {
		d.PaidAtCheckout = checkoutPayments{"inv-late": true}
	})

	r, err := f.svc.SendDueReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	assert.Nil(t, r)
	assert.Empty(t, f.mail.sent)
	assert.Empty(t, book.recorded)
}

func TestSendDueReminder_orderNotPaidAtCheckoutIsReminded(t *testing.T) {
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	f := reminding(t, late(nil), weekly, book, tenDays, func(d *appdocuments.Deps) {
		d.PaidAtCheckout = checkoutPayments{}
	})

	r, err := f.svc.SendDueReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	require.NotNil(t, r)
	assert.Len(t, f.mail.sent, 1)
}

func TestSendReminder_byHandRefusedForAnOrderPaidAtCheckout(t *testing.T) {
	f := reminding(t, late(nil), weekly, &reminderBook{sent: map[string][]invoices.Reminder{}}, tenDays, func(d *appdocuments.Deps) {
		d.PaidAtCheckout = checkoutPayments{"inv-late": true}
	})

	_, err := f.svc.SendReminder(context.Background(), "inv-late")

	assert.ErrorIs(t, err, invoices.ErrPaidAtCheckout)
	assert.Empty(t, f.mail.sent)
}
