package documents_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/invoices"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// keptHistory is the sent-message history as the documents see it: saved
// before sending (err: not saved, not sent), a key sent once.
type keptHistory struct {
	kept []mcDomain.SentEmail
	err  error
}

func (h *keptHistory) Keep(ctx context.Context, e mcDomain.SentEmail, send func(context.Context) error) error {
	if h.err != nil {
		return fmt.Errorf("not saved: %w", h.err)
	}
	for _, k := range h.kept {
		if e.DedupeKey != "" && k.DedupeKey == e.DedupeKey {
			return mcDomain.ErrSentEmailDuplicate
		}
	}
	h.kept = append(h.kept, e)
	return send(ctx)
}

func TestReminder_isSavedBeforeItGoesWithItsInvoicesOrderAndCustomer(t *testing.T) {
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	inv := late(ptr("c-1"))
	inv.SalesOrderID = ptr("so-1")
	f := reminding(t, inv, weekly, book, tenDays)

	_, err := f.svc.SendDueReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	require.Len(t, f.history.kept, 1)
	k := f.history.kept[0]
	assert.Equal(t, mcDomain.SentEmailSourcePaymentReminder, k.Source)
	assert.Equal(t, messaging.ChannelEmail, k.Channel)
	assert.Equal(t, f.mail.sent[0].To, k.Recipient)
	assert.Equal(t, f.mail.sent[0].Subject, k.Subject)
	assert.Equal(t, f.mail.sent[0].HTMLBody, k.HTMLBody, "the exact words")
	assert.Equal(t, "so-1", k.SalesOrderID)
	assert.Equal(t, "c-1", k.CustomerID)
	assert.Equal(t, "reminder:inv-late:1", k.DedupeKey, "sent by itself: once per reminder")
}

func TestReminder_notSavedIsNotSent(t *testing.T) {
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	f := reminding(t, late(nil), weekly, book, tenDays)
	f.history.err = errors.New("db down")

	_, err := f.svc.SendDueReminder(context.Background(), "inv-late")

	assert.Error(t, err)
	assert.Empty(t, f.mail.sent)
	assert.Empty(t, book.recorded)
}

func TestReminder_cutOffBeforeItWasRecordedIsNeverSentAgainByItself(t *testing.T) {
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	f := reminding(t, late(nil), weekly, book, tenDays)
	f.history.kept = []mcDomain.SentEmail{{DedupeKey: "reminder:inv-late:1"}}

	r, err := f.svc.SendDueReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	assert.Nil(t, r)
	assert.Empty(t, f.mail.sent, "saved the first time: not sent twice")
}

func TestReminder_byHandHasNoKey(t *testing.T) {
	book := &reminderBook{sent: map[string][]invoices.Reminder{}}
	f := reminding(t, late(nil), weekly, book, tenDays)

	_, err := f.svc.SendReminder(context.Background(), "inv-late")

	require.NoError(t, err)
	require.Len(t, f.history.kept, 1)
	assert.Empty(t, f.history.kept[0].DedupeKey, "staff asked: it goes each time")
}

func TestSignedQuote_isSavedForTheCustomer(t *testing.T) {
	f := onlineSetup(t, signing)
	token := f.sendOnline(t)
	f.history.kept = nil

	_, err := f.svc.AcceptQuote(context.Background(), token, appdocuments.AnswerInput{Name: "Jan Voorbeeld", Email: "jan@example.com", Signature: drawing(t)})

	require.NoError(t, err)
	require.Len(t, f.history.kept, 1)
	k := f.history.kept[0]
	assert.Equal(t, mcDomain.SentEmailSourceSignedQuote, k.Source)
	assert.Equal(t, "jan@example.com", k.Recipient)
	assert.Equal(t, "c-1", k.CustomerID)
}

// Quote, order and invoice emails are their document's own sends, read
// by the Sent list from there: not saved twice.
func TestDocumentEmails_areNotSavedTwice(t *testing.T) {
	f, _ := quoteSends(t, 2)

	_, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com"}, Subject: "Quote", Body: "Hi"})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 1)
	assert.Empty(t, f.history.kept)
}
