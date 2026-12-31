package documents_test

import (
	"context"
	"html"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// builtInEmails writes document emails from the built-in Message Center
// templates, as the shop's would be, and a written text in a frame.
type builtInEmails struct {
	keys    []string
	values  []map[string]any
	written []string
}

func (b *builtInEmails) Template(_ context.Context, key string, lang locale.Locale, values map[string]any) (*mcDomain.DocumentEmail, error) {
	b.keys, b.values = append(b.keys, key), append(b.values, values)
	d, ok := mcDomain.DefaultTemplateFor(key, lang)
	if !ok {
		return nil, mcDomain.ErrTemplateNotFound
	}
	return &mcDomain.DocumentEmail{Subject: mcDomain.Render(d.Template.Subject, values, func(s string) string { return s }),
		HTML: mcDomain.Render(d.Template.Body, values, html.EscapeString),
		Text: mcDomain.Render(d.Template.TextBody, values, func(s string) string { return s }), Language: lang}, nil
}

func (b *builtInEmails) Written(_ context.Context, subject, message string) (*mcDomain.DocumentEmail, error) {
	b.written = append(b.written, message)
	return &mcDomain.DocumentEmail{Subject: subject, HTML: "<frame>" + message + "</frame>", Text: message}, nil
}

// ofOrder makes inv-1 (owing, Dutch) the invoice of order so-1, its
// customer c-1, sent with the Message Center's templates.
func ofOrder(emails *builtInEmails) func(*appdocuments.Deps) {
	return func(d *appdocuments.Deps) {
		owing(d)
		inv := *d.Invoices.(stubInvoices)["inv-1"]
		inv.SalesOrderID, inv.CustomerID = ptr("so-1"), ptr("c-1")
		d.Invoices.(stubInvoices)["inv-1"] = &inv
		d.Emails = emails
	}
}

// #409: an invoice of an order goes with the Message Center's template,
// naming the order the customer knows and greeting them by first name.
func TestInvoiceEmail_theMessageCentersTemplateNamingTheOrder(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, ofOrder(emails))

	got, err := f.svc.InvoiceEmail(context.Background(), "inv-1")

	require.NoError(t, err)
	assert.Equal(t, mcDomain.DefaultInvoiceDue, got.TemplateKey)
	assert.Equal(t, "Factuur voor je bestelling #{order_number}", got.Subject, "placeholders, filled when it goes out")
	assert.Contains(t, got.Body, "Hoi {customer_first_name},")
	assert.Contains(t, got.Body, "{unpaid}")
	assert.Equal(t, "CO-1001", got.Values[workflows.POrderNumber])
	assert.Equal(t, "Jan", got.Values[workflows.PCustomerFirstName])
}

func TestSendIssued_anUnchangedTextGoesAsTheTemplateInTheShopsLook(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, ofOrder(emails))
	offered, err := f.svc.InvoiceEmail(context.Background(), "inv-1")
	require.NoError(t, err)

	_, err = f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: offered.Subject, Body: offered.Body})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 1)
	m := f.mail.sent[0]
	assert.Equal(t, "Factuur voor je bestelling #CO-1001", m.Subject)
	assert.Contains(t, m.HTMLBody, `<table role="presentation"`, "the built-in emails' layout")
	assert.Contains(t, m.HTMLBody, "Hoi Jan,")
	assert.Contains(t, m.Body, "De factuur van je bestelling #CO-1001 zit in de bijlage.")
	assert.NotContains(t, m.Subject+m.Body, "2026-0001", "the invoice number stays on the PDF")
	require.Len(t, m.Attachments, 1, "the PDF goes along")
	assert.Equal(t, "Factuur voor je bestelling #CO-1001", f.sends.finished[0].Subject, "kept as it went out")
	assert.Empty(t, emails.written)
}

func TestSendIssued_aChangedTextGoesAsWrittenInTheShopsFrame(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, ofOrder(emails))

	_, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "Bestelling {order_number}", Body: "Hoi {customer_first_name}, zie bijlage."})

	require.NoError(t, err)
	m := f.mail.sent[0]
	assert.Equal(t, "Bestelling CO-1001", m.Subject)
	assert.Equal(t, "<frame>Hoi Jan, zie bijlage.</frame>", m.HTMLBody)
	assert.Equal(t, []string{"Hoi Jan, zie bijlage."}, emails.written)
}

// A workflow's own text keeps going, with its old placeholders, in the
// shop's frame.
func TestInvoiceEmail_aWorkflowsOwnTextGoesInstead(t *testing.T) {
	emails := &builtInEmails{}
	own := workflows.Workflow{ID: "wf-own", Name: "Own", IsDefault: true, PaymentTermDays: 14,
		EmailSubjects: map[string]string{"nl": "Factuur {invoice_number}"}, EmailBodies: map[string]string{"nl": "Graag {amount}."}}
	f := setup(t, ofOrder(emails), func(d *appdocuments.Deps) { d.Workflows = stubWorkflows{own} })

	got, err := f.svc.InvoiceEmail(context.Background(), "inv-1")
	require.NoError(t, err)
	assert.Empty(t, got.TemplateKey)
	assert.Equal(t, "Factuur {invoice_number}", got.Subject)

	_, err = f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: got.Subject, Body: got.Body})
	require.NoError(t, err)
	assert.Equal(t, "Factuur 2026-0001", f.mail.sent[0].Subject)
	assert.Equal(t, "<frame>Graag € 12,10.</frame>", f.mail.sent[0].HTMLBody)
}

func TestInvoiceEmail_withoutAnOrderNamesTheInvoice(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, owing, func(d *appdocuments.Deps) { d.Emails = emails })

	got, err := f.svc.InvoiceEmail(context.Background(), "inv-1")

	require.NoError(t, err)
	assert.Contains(t, got.Subject, "Factuur {invoice_number} van ")
	assert.NotContains(t, got.Subject+got.Body, "#")
	assert.Contains(t, got.Body, "Hoi,")
}

func TestInvoiceEmail_aPaidInvoiceGetsThePaidTemplate(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, paidAndOpen, func(d *appdocuments.Deps) { d.Emails = emails })

	got, err := f.svc.InvoiceEmail(context.Background(), "inv-paid")

	require.NoError(t, err)
	assert.Equal(t, mcDomain.DefaultInvoicePaid, got.TemplateKey)
	assert.Contains(t, got.Body, "Deze is al betaald")
}

// A credit note goes with its own template (it went with the paid
// invoice's text before), naming the invoice it credits.
func TestInvoiceEmail_aCreditNoteGetsItsOwnTemplate(t *testing.T) {
	emails := &builtInEmails{}
	f := setup(t, ofOrder(emails), func(d *appdocuments.Deps) {
		day := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
		d.Invoices.(stubInvoices)["cn-1"] = &invoices.Invoice{ID: "cn-1", Number: "2026-0003", Status: invoices.Issued, Language: "en", IssueDate: &day,
			Currency: "EUR", CreditsInvoiceID: ptr("inv-1"), CreditsNumber: "2026-0001", BillTo: invoices.BillTo{Name: "Jan Voorbeeld", Email: "billing@example.com"},
			Lines: []invoices.Line{{Description: "Koffie", QuantityMilli: -1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}}
	})

	got, err := f.svc.InvoiceEmail(context.Background(), "cn-1")

	require.NoError(t, err)
	assert.Equal(t, mcDomain.DefaultCreditNote, got.TemplateKey)
	assert.Equal(t, "Credit note for your order #CO-1001", got.Subject, "the order of the invoice it credits")
	assert.Contains(t, got.Body, "of invoice 2026-0001")
}

func TestSendReminder_theMessageCentersTemplate(t *testing.T) {
	emails := &builtInEmails{}
	plain := workflows.Workflow{ID: "wf-1", Name: "Plain", IsDefault: true, Reminders: weekly.Reminders}
	inv := late(nil)
	inv.SalesOrderID = ptr("so-1")
	f := reminding(t, inv, plain, &reminderBook{sent: map[string][]invoices.Reminder{}}, tenDays, func(d *appdocuments.Deps) { d.Emails = emails })

	_, err := f.svc.SendReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 1)
	assert.Equal(t, "Herinnering: de factuur van je bestelling #CO-1001 staat nog open", f.mail.sent[0].Subject)
	assert.Contains(t, f.mail.sent[0].HTMLBody, "staat nog")
	assert.Equal(t, []string{mcDomain.DefaultInvoiceReminder}, emails.keys)
	assert.Equal(t, 1, emails.values[0]["reminder_count"])
}

func TestSendReminder_aWorkflowsOwnReminderInTheShopsFrame(t *testing.T) {
	emails := &builtInEmails{}
	f := reminding(t, late(nil), weekly, &reminderBook{sent: map[string][]invoices.Reminder{}}, tenDays, func(d *appdocuments.Deps) { d.Emails = emails })

	_, err := f.svc.SendReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	assert.Equal(t, "Herinnering 1 voor 2026-0009", f.mail.sent[0].Subject)
	require.Len(t, emails.written, 1)
	assert.Contains(t, f.mail.sent[0].HTMLBody, "<frame>Nog ")
	assert.Empty(t, emails.keys)
}

func TestSendPlanned_theTemplateFollowsWhetherItIsPaidWhenItGoes(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	emails := &builtInEmails{}
	var invs stubInvoices
	f := setup(t, paidAndOpen, func(d *appdocuments.Deps) {
		d.Emails, d.Now, invs = emails, func() time.Time { return now }, d.Invoices.(stubInvoices)
	})
	offered, err := f.svc.InvoiceEmail(context.Background(), "inv-open")
	require.NoError(t, err)
	at := now.Add(time.Hour)
	planned, err := f.svc.SendIssued(context.Background(), "inv-open", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: offered.Subject, Body: offered.Body, ScheduledFor: &at})
	require.NoError(t, err)
	invs["inv-open"].Payments = []invoices.Payment{{AmountMinor: 1210}} // paid in full before it goes
	now = at

	require.NoError(t, f.svc.SendPlanned(context.Background(), "inv-open", planned.ID))

	require.Len(t, f.mail.sent, 1)
	assert.Contains(t, f.mail.sent[0].Body, "Deze is al betaald", "paid since it was planned: the paid template")
	assert.Empty(t, emails.written)
}
