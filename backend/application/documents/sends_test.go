package documents_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/invoices"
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

func (b *sendBook) RecordSend(_ context.Context, s *invoices.Send) error {
	s.ID = "send-" + time.Now().Format("150405.000000")
	b.created = append(b.created, *s)
	if b.byID == nil {
		b.byID = map[string]*invoices.Send{}
	}
	c := *s
	b.byID[s.ID] = &c
	return nil
}

func (b *sendBook) FinishSend(_ context.Context, s *invoices.Send) error {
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
	f := setup(t)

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
	require.Len(t, f.sends.created, 1)
	assert.Empty(t, f.sends.created[0].Recipients, "who it went to is not kept")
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
	assert.Empty(t, f.sends.finished[0].Recipients)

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
