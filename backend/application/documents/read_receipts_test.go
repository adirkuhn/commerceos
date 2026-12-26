package documents_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/invoices"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// stamper asks every kind that asks for a receipt to receipts@example.com
// (the shop's settings left to application/messagecenter).
type stamper struct{ sources []mcDomain.SentEmailSource }

func (s *stamper) Stamp(_ context.Context, _ messaging.Client, source mcDomain.SentEmailSource, toCustomer bool, msg messaging.Message) messaging.Message {
	s.sources = append(s.sources, source)
	msg = messaging.WithMessageID("shop@example.com", msg)
	if source.AsksReadReceipt(toCustomer) {
		msg.ReceiptTo = "receipts@example.com"
	}
	return msg
}

func TestSendIssued_eachEmailHasItsOwnMessageIDKeptWithTheSend(t *testing.T) {
	st := &stamper{}
	f := setup(t, func(d *appdocuments.Deps) { d.Receipts = st })

	_, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com", "b@example.com"}, Subject: "Factuur", Body: "Graag."})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 2)
	a, b := f.mail.sent[0], f.mail.sent[1]
	assert.NotEmpty(t, a.MessageID)
	assert.NotEqual(t, a.MessageID, b.MessageID, "one email per address, each its own Message-ID")
	assert.Equal(t, "receipts@example.com", a.ReceiptTo, "an invoice asks for a read receipt")
	assert.Equal(t, []mcDomain.SentEmailSource{mcDomain.SentEmailSourceInvoice, mcDomain.SentEmailSourceInvoice}, st.sources)
	require.Len(t, f.sends.finished, 1)
	assert.Equal(t, []string{a.MessageID, b.MessageID}, f.sends.finished[0].MessageIDs, "in the order of the recipients")
}

func TestSendIssued_withoutAStamperStillGivesEachEmailAMessageID(t *testing.T) {
	f := setup(t)

	_, err := f.svc.SendIssued(context.Background(), "inv-1", invoices.SendRequest{Method: invoices.SendEmail,
		Recipients: []string{"a@example.com"}, Subject: "Factuur"})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 1)
	assert.NotEmpty(t, f.mail.sent[0].MessageID)
	assert.Empty(t, f.mail.sent[0].ReceiptTo)
	assert.Equal(t, []string{f.mail.sent[0].MessageID}, f.sends.finished[0].MessageIDs)
}

func TestSendDocument_quoteEmailsKeepTheirMessageIDs(t *testing.T) {
	st := &stamper{}
	sends := newMemSends()
	f := setup(t, func(d *appdocuments.Deps) {
		d.DB, d.QuoteSends, d.Receipts, d.Now = txDB(t, 2), sends, st, func() time.Time { return sendNow }
	})

	snd, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com", "b@example.com"}, Subject: "Quote Q-0007", Body: "Hello"})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 2)
	assert.Equal(t, "receipts@example.com", f.mail.sent[1].ReceiptTo)
	assert.Equal(t, []mcDomain.SentEmailSource{mcDomain.SentEmailSourceQuote, mcDomain.SentEmailSourceQuote}, st.sources)
	assert.Equal(t, []string{f.mail.sent[0].MessageID, f.mail.sent[1].MessageID}, snd.MessageIDs)
	assert.Equal(t, snd.MessageIDs, sends.byID[snd.ID].MessageIDs, "kept with the send")
}

func TestSendReminder_isSavedWithItsMessageIDAndAsksNoReceipt(t *testing.T) {
	st := &stamper{}
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	f := reminding(t, late(ptr("c-1")), weekly, book, tenDays, func(d *appdocuments.Deps) { d.Receipts = st })

	_, err := f.svc.SendReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 1)
	assert.Empty(t, f.mail.sent[0].ReceiptTo, "a payment reminder asks for none")
	require.Len(t, f.history.kept, 1)
	assert.Equal(t, f.mail.sent[0].MessageID, f.history.kept[0].MessageID)
}
