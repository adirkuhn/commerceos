package documents_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/sendstate"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/workflows"
)

// sendBook keeps sends in memory.
type sendBook struct {
	created  []invoices.Send
	finished []invoices.Send
	byID     map[string]*invoices.Send
}

func (b *sendBook) Sends(_ context.Context, invoiceID string) ([]invoices.Send, error) {
	var out []invoices.Send
	for _, s := range b.created {
		if s.InvoiceID == invoiceID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (b *sendBook) Send(_ context.Context, invoiceID, id string) (*invoices.Send, error) {
	if s, ok := b.byID[id]; ok && s.InvoiceID == invoiceID {
		c := *s
		return &c, nil
	}
	return nil, invoices.ErrSendNotFound
}

// RecordSend keeps a send, or returns the one kept under its key.
func (b *sendBook) RecordSend(_ context.Context, s *invoices.Send) (*invoices.Send, error) {
	for _, prev := range b.byID {
		if s.IdempotencyKey != "" && prev.IdempotencyKey == s.IdempotencyKey {
			c := *prev
			if !s.SameAs(c) {
				return nil, invoices.ErrSendKeyReused
			}
			return &c, nil
		}
	}
	s.ID = fmt.Sprint("send-", len(b.created)+1)
	b.created = append(b.created, *s)
	if b.byID == nil {
		b.byID = map[string]*invoices.Send{}
	}
	c := *s
	b.byID[s.ID] = &c
	return nil, nil
}

// ClaimSend takes a due, waiting send, as the table's conditional update.
func (b *sendBook) ClaimSend(_ context.Context, invoiceID, id string, now time.Time) (*invoices.Send, error) {
	s, ok := b.byID[id]
	if !ok || s.InvoiceID != invoiceID || s.Claim(now) != nil {
		return nil, nil
	}
	c := *s
	return &c, nil
}

// FinishSend stores how an open send ended, as the table's conditional update.
func (b *sendBook) FinishSend(_ context.Context, s *invoices.Send) error {
	cur, ok := b.byID[s.ID]
	if !ok || cur.SentAt != nil || cur.FailedAt != nil || cur.CancelledAt != nil || (s.CancelledAt != nil && cur.ClaimedAt != nil) {
		return invoices.ErrSendNotWaiting
	}
	b.finished = append(b.finished, *s)
	c := *s
	b.byID[s.ID] = &c
	return nil
}

type einvoicer struct{}

func (einvoicer) Write(inv invoices.Invoice, _ settings.CompanyProfile, _ []vat.Code, pdf *appdocuments.File) (*appdocuments.File, error) {
	return &appdocuments.File{Name: "invoice-" + inv.Number + ".xml", Data: append([]byte("<Invoice>"), pdf.Data...)}, nil
}

func TestInvoiceEmail_theWorkflowsEmailAndTheBillingAddress(t *testing.T) {
	f := setup(t, owing)

	got, err := f.svc.InvoiceEmail(context.Background(), "inv-1")

	require.NoError(t, err)
	assert.Equal(t, []string{"billing@example.com"}, got.To)
	assert.Equal(t, workflows.StandardEmailSubject("nl"), got.Subject)
	assert.Equal(t, workflows.StandardEmailBody("nl"), got.Body)
	assert.Equal(t, "2026-0001", got.Values[workflows.PInvoiceNumber])
	assert.Equal(t, "nl", got.Language)

	_, err = f.svc.InvoiceEmail(context.Background(), "inv-dft")
	assert.ErrorIs(t, err, invoices.ErrNotIssued)
}

// owing gives inv-1 a line, so it has money left to pay.
func owing(d *appdocuments.Deps) {
	inv := *d.Invoices.(stubInvoices)["inv-1"]
	inv.Lines = []invoices.Line{{Description: "Koffie", QuantityMilli: 1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}
	d.Invoices.(stubInvoices)["inv-1"] = &inv
}

// paidAndOpen are inv-paid, paid in full, and inv-open, with money still
// to pay, following the trade workflow.
func paidAndOpen(d *appdocuments.Deps) {
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	line := []invoices.Line{{Description: "Koffie", QuantityMilli: 1000, UnitPriceMinor: 1000, VATRateBasisPoints: 2100}}
	for id, paid := range map[string]int64{"inv-paid": 1210, "inv-open": 500} {
		d.Invoices.(stubInvoices)[id] = &invoices.Invoice{ID: id, Number: "2026-0002", Status: invoices.Issued, Language: "nl", IssueDate: &day,
			DueDate: &day, Currency: "EUR", WorkflowID: &trade.ID, Lines: line, BillTo: invoices.BillTo{Name: "Jan Voorbeeld", Email: "billing@example.com"},
			Payments: []invoices.Payment{{AmountMinor: paid}}}
	}
	d.Workflows = stubWorkflows{trade}
}

func TestInvoiceEmail_paidTextsWhenNothingIsLeftToPay(t *testing.T) {
	f := setup(t, paidAndOpen)

	paid, err := f.svc.InvoiceEmail(context.Background(), "inv-paid")
	require.NoError(t, err)
	open, err := f.svc.InvoiceEmail(context.Background(), "inv-open")
	require.NoError(t, err)

	assert.Equal(t, workflows.StandardPaidEmailSubject("nl"), paid.Subject)
	assert.Equal(t, workflows.StandardPaidEmailBody("nl"), paid.Body)
	subject, body := trade.EmailFor("nl", false)
	assert.Equal(t, subject, open.Subject)
	assert.Equal(t, body, open.Body)
}

func TestSendInvoiceByItself_aPaidInvoiceGoesWithThePaidTexts(t *testing.T) {
	f := setup(t, paidAndOpen)

	require.NoError(t, f.svc.SendInvoiceByItself(context.Background(), "inv-paid"))

	require.Len(t, f.mail.sent, 1)
	assert.Contains(t, f.mail.sent[0].Subject, "Factuur 2026-0002")
	assert.Contains(t, f.mail.sent[0].Subject, "(betaald)")
}

func TestSendPlanned_unchangedTextFollowsWhetherItIsPaidWhenItGoes(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	f := setup(t, paidAndOpen, func(d *appdocuments.Deps) { d.Now = func() time.Time { return now } })
	at := now.Add(time.Hour)
	subject, body := trade.EmailFor("nl", false)
	asOffered, err := f.svc.SendIssued(context.Background(), "inv-paid", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: subject, Body: body, ScheduledFor: &at})
	require.NoError(t, err)
	edited, err := f.svc.SendIssued(context.Background(), "inv-paid", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "Mijn eigen onderwerp", Body: body, ScheduledFor: &at})
	require.NoError(t, err)
	now = at

	require.NoError(t, f.svc.SendPlanned(context.Background(), "inv-paid", asOffered.ID))
	require.NoError(t, f.svc.SendPlanned(context.Background(), "inv-paid", edited.ID))

	require.Len(t, f.mail.sent, 2)
	assert.Contains(t, f.mail.sent[0].Subject, "(betaald)", "paid since it was planned: the paid text")
	assert.Equal(t, "Mijn eigen onderwerp", f.mail.sent[1].Subject, "a text the shop wrote goes as written")
}

func TestSendIssued_emailsEachAddressFilledInWithPDFAndUBL(t *testing.T) {
	f := setup(t)

	snd, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com", "b@example.com"}, Subject: "Factuur {invoice_number}", Body: "Graag {amount}.", AttachUBL: true})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 2)
	assert.Equal(t, "a@example.com", f.mail.sent[0].To)
	assert.Equal(t, "b@example.com", f.mail.sent[1].To)
	m := f.mail.sent[0]
	assert.Equal(t, "Factuur 2026-0001", m.Subject)
	assert.Equal(t, "<p>Graag € 0,00.</p>", m.HTMLBody)
	require.Len(t, m.Attachments, 2)
	assert.Equal(t, "invoice-2026-0001.pdf", m.Attachments[0].Filename)
	assert.Equal(t, "invoice-2026-0001.xml", m.Attachments[1].Filename)
	assert.Equal(t, "application/xml", m.Attachments[1].ContentType)
	require.NotNil(t, snd.SentAt)
	require.Len(t, f.sends.finished, 1)
	kept := f.sends.finished[0]
	assert.Equal(t, []string{"a@example.com", "b@example.com"}, kept.Recipients, "who it went to is kept")
	assert.Equal(t, "Factuur 2026-0001", kept.Subject, "as it went out")
	assert.Equal(t, "Graag € 0,00.", kept.Body)
}

func TestSendIssued_keptBeforeTheEmailGoes(t *testing.T) {
	f := setup(t)
	f.mail.before = func() {
		require.Len(t, f.sends.created, 1, "the send is kept before its email goes")
		assert.Equal(t, sendstate.Sending, f.sends.created[0].State(time.Now()))
	}

	snd, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "Factuur"})

	require.NoError(t, err)
	assert.NotNil(t, snd.SentAt)
	require.Len(t, f.sends.finished, 1)
	assert.NotNil(t, f.sends.finished[0].SentAt)
}

func TestSendIssued_sameKeySendsOnce(t *testing.T) {
	f := setup(t)
	in := invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{"a@example.com"}, Subject: "Factuur", IdempotencyKey: "click-1"}

	first, err := f.svc.SendIssued(context.Background(), "inv-1", in)
	require.NoError(t, err)
	again, err := f.svc.SendIssued(context.Background(), "inv-1", in)

	require.NoError(t, err)
	assert.Len(t, f.mail.sent, 1, "a double click emails once")
	assert.Equal(t, first.ID, again.ID, "the repeat gets the first send back")
}

func TestSendIssued_keyForAnotherSendRefused(t *testing.T) {
	f := setup(t)
	_, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendManual, IdempotencyKey: "k"})
	require.NoError(t, err)

	_, err = f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "Factuur", IdempotencyKey: "k"})

	assert.ErrorIs(t, err, invoices.ErrSendKeyReused)
	assert.Empty(t, f.mail.sent)
}

func TestSendIssued_aFailedEmailIsKeptAsFailed(t *testing.T) {
	f := setup(t)
	f.mail.err = errors.New("smtp down")

	_, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "Factuur"})

	assert.ErrorContains(t, err, "smtp down")
	require.Len(t, f.sends.finished, 1)
	assert.NotNil(t, f.sends.finished[0].FailedAt)
	assert.Nil(t, f.sends.finished[0].SentAt)
	assert.Equal(t, []string{"a@example.com"}, f.sends.finished[0].Recipients, "a failed email is kept")
	assert.Equal(t, "smtp down", f.sends.finished[0].Error, "with why it failed")
}

func TestSendPlanned_aClaimedEmailCannotBeCancelled(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	f := setup(t, func(d *appdocuments.Deps) { d.Now = func() time.Time { return now } })
	at := now.Add(time.Hour)
	snd, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "x", ScheduledFor: &at})
	require.NoError(t, err)
	now = at
	f.mail.before = func() {
		_, err := f.svc.CancelSend(context.Background(), "inv-1", snd.ID)
		assert.ErrorIs(t, err, invoices.ErrSendNotWaiting, "it is going out")
	}

	require.NoError(t, f.svc.SendPlanned(context.Background(), "inv-1", snd.ID))

	assert.Len(t, f.mail.sent, 1)
}

func TestSendIssued_laterSendsNothingNow(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	f := setup(t, func(d *appdocuments.Deps) { d.Now = func() time.Time { return now } })
	at := now.Add(time.Hour)

	snd, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "Factuur {invoice_number}", Body: "Hallo", ScheduledFor: &at})

	require.NoError(t, err)
	assert.Empty(t, f.mail.sent)
	assert.True(t, snd.Waiting())

	require.NoError(t, f.svc.SendPlanned(context.Background(), "inv-1", snd.ID))
	assert.Empty(t, f.mail.sent, "not its time yet")

	now = at
	require.NoError(t, f.svc.SendPlanned(context.Background(), "inv-1", snd.ID))
	require.Len(t, f.mail.sent, 1)
	assert.Equal(t, "Factuur 2026-0001", f.mail.sent[0].Subject)
	require.Len(t, f.sends.finished, 1)
	assert.NotNil(t, f.sends.finished[0].SentAt)
	assert.Equal(t, []string{"a@example.com"}, f.sends.finished[0].Recipients)
	assert.Equal(t, "Factuur 2026-0001", f.sends.finished[0].Subject, "kept as it went out")
	assert.Equal(t, "Hallo", f.sends.finished[0].Body)

	require.NoError(t, f.svc.SendPlanned(context.Background(), "inv-1", snd.ID))
	assert.Len(t, f.mail.sent, 1, "sent once")
}

func TestCancelSend(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	f := setup(t, func(d *appdocuments.Deps) { d.Now = func() time.Time { return now } })
	at := now.Add(time.Hour)
	snd, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "x", ScheduledFor: &at})
	require.NoError(t, err)

	got, err := f.svc.CancelSend(context.Background(), "inv-1", snd.ID)

	require.NoError(t, err)
	assert.NotNil(t, got.CancelledAt)
	now = at
	require.NoError(t, f.svc.SendPlanned(context.Background(), "inv-1", snd.ID))
	assert.Empty(t, f.mail.sent, "a cancelled email does not go")
	_, err = f.svc.CancelSend(context.Background(), "inv-1", snd.ID)
	assert.ErrorIs(t, err, invoices.ErrSendNotWaiting)
}

func TestSendIssued_markedAsSent(t *testing.T) {
	f := setup(t)

	snd, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendManual})

	require.NoError(t, err)
	assert.Empty(t, f.mail.sent)
	assert.Equal(t, invoices.SendManual, snd.Method)
	assert.Len(t, f.sends.created, 1)
}

func TestSendIssued_refused(t *testing.T) {
	f := setup(t)
	_, err := f.svc.SendIssued(context.Background(), "inv-dft", invoices.SendRequest{Method: invoices.SendManual})
	assert.ErrorIs(t, err, invoices.ErrNotIssued)
	_, err = f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail, Subject: "x"})
	assert.ErrorIs(t, err, invoices.ErrSendNoRecipient)
	assert.Empty(t, f.sends.created)
}

func TestInvoiceUBL_withItsPDF(t *testing.T) {
	f := setup(t)

	file, err := f.svc.InvoiceUBL(context.Background(), "inv-1")

	require.NoError(t, err)
	assert.Equal(t, "invoice-2026-0001.xml", file.Name)
	assert.Equal(t, []byte("<Invoice>%PDF-test"), file.Data)
}

// The issue's own story: issued unpaid, then paid, then moved to another
// workflow -- the send form is filled in for what the invoice is now.
func TestInvoiceEmail_followsTheInvoiceAsItIsNow(t *testing.T) {
	other := workflows.Workflow{ID: "wf-other", Name: "Other", PaymentTermDays: 14, NumberFormat: workflows.StandardNumberFormat,
		EmailSubjects: map[string]string{"nl": "Andere factuur {invoice_number}"}, EmailBodies: map[string]string{},
		PaidEmailSubjects: map[string]string{"nl": "Andere factuur {invoice_number}, betaald"}, PaidEmailBodies: map[string]string{}}
	var all stubInvoices
	f := setup(t, paidAndOpen, func(d *appdocuments.Deps) { d.Workflows, all = stubWorkflows{trade, other}, d.Invoices.(stubInvoices) })
	email := func() string {
		t.Helper()
		e, err := f.svc.InvoiceEmail(context.Background(), "inv-open")
		require.NoError(t, err)
		return e.Subject
	}
	inv := all["inv-open"]

	unpaid, _ := trade.EmailFor("nl", false)
	assert.Equal(t, unpaid, email(), "issued and still to pay")

	inv.Payments = append(inv.Payments, invoices.Payment{AmountMinor: 710})
	paid, _ := trade.EmailFor("nl", true)
	assert.Equal(t, paid, email(), "paid in full since")

	inv.WorkflowID = &other.ID
	assert.Equal(t, "Andere factuur {invoice_number}, betaald", email(), "moved to another workflow: its paid text")

	inv.Payments = inv.Payments[:1]
	assert.Equal(t, "Andere factuur {invoice_number}", email(), "and its text asking to pay")
}
