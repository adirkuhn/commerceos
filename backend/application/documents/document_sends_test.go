package documents_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/quotes"
	"github.com/adirkuhn/commerceos/domain/sendstate"
)

// txDB answers n transactions.
func txDB(t *testing.T, n int) *gorm.DB {
	t.Helper()
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	for range n {
		mock.ExpectBegin()
		mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
	}
	return db
}

// memSends keeps sends in memory.
type memSends struct {
	byID map[string]*docsend.Send
	due  []docsend.Due
}

func newMemSends() *memSends { return &memSends{byID: map[string]*docsend.Send{}} }

func (m *memSends) List(_ context.Context, documentID string) ([]docsend.Send, error) {
	var out []docsend.Send
	for i := 1; i <= len(m.byID); i++ {
		if s := m.byID[fmt.Sprint("s-", i)]; s != nil && s.DocumentID == documentID {
			out = append(out, *s)
		}
	}
	return out, nil
}

func (m *memSends) Get(_ context.Context, documentID, id string) (*docsend.Send, error) {
	s, ok := m.byID[id]
	if !ok || s.DocumentID != documentID {
		return nil, docsend.ErrNotFound
	}
	c := *s
	return &c, nil
}

// Create keeps a send, or returns the one kept under its key.
func (m *memSends) Create(_ context.Context, s *docsend.Send) (*docsend.Send, error) {
	for _, prev := range m.byID {
		if s.IdempotencyKey != "" && prev.IdempotencyKey == s.IdempotencyKey {
			c := *prev
			return &c, nil
		}
	}
	s.ID = fmt.Sprint("s-", len(m.byID)+1)
	c := *s
	m.byID[s.ID] = &c
	return nil, nil
}

// Claim takes a due, waiting send, as the table's conditional update.
func (m *memSends) Claim(_ context.Context, documentID, id string, now time.Time) (*docsend.Send, error) {
	s, ok := m.byID[id]
	if !ok || s.DocumentID != documentID || s.Claim(now) != nil {
		return nil, nil
	}
	c := *s
	return &c, nil
}

// Update stores how an open send ended, as the table's conditional update.
func (m *memSends) Update(_ context.Context, s *docsend.Send) error {
	cur, ok := m.byID[s.ID]
	if !ok || cur.SentAt != nil || cur.FailedAt != nil || cur.CancelledAt != nil || (s.CancelledAt != nil && cur.ClaimedAt != nil) {
		return docsend.ErrNotWaiting
	}
	c := *s
	m.byID[s.ID] = &c
	return nil
}

func (m *memSends) Due(context.Context, time.Time) ([]docsend.Due, error) { return m.due, nil }

var sendNow = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func quoteSends(t *testing.T, txs int) (fixture, *memSends) {
	f, sends, _ := quoteSendsAt(t, txs)
	return f, sends
}

// quoteSendsAt is quoteSends with its clock, starting at sendNow.
func quoteSendsAt(t *testing.T, txs int) (fixture, *memSends, *time.Time) {
	sends, clock := newMemSends(), sendNow
	f := setup(t, func(d *appdocuments.Deps) {
		d.DB, d.QuoteSends, d.Now = txDB(t, txs), sends, func() time.Time { return clock }
	})
	return f, sends, &clock
}

func TestDocumentEmail_theQuotesStandardEmailInItsLanguage(t *testing.T) {
	f, _ := quoteSends(t, 0)

	e, err := f.svc.DocumentEmail(context.Background(), appdocuments.SendQuote, "q-7")

	require.NoError(t, err)
	assert.Equal(t, []string{"billing@example.com"}, e.To, "the customer's billing address")
	assert.Equal(t, "pt-BR", e.Language)
	assert.Equal(t, "Orçamento Q-0007 de Example Shop B.V.", e.Subject)
	assert.Contains(t, e.Body, "Prezado(a) Beispiel GmbH,")
}

func TestSendDocument_emailsEachAddressAndRecordsIt(t *testing.T) {
	f, sends := quoteSends(t, 2)
	f.mail.before = func() {
		require.Len(t, sends.byID, 1, "the send is kept before its email goes")
		assert.Equal(t, sendstate.Sending, sends.byID["s-1"].State(sendNow))
		assert.Empty(t, f.outbox.Events, "announced once it went")
	}

	snd, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com", "b@example.com"}, Subject: "Quote Q-0007", Body: "Hello\n\nSee attached"})

	require.NoError(t, err)
	assert.Equal(t, sendNow, *snd.SentAt)
	require.Len(t, f.mail.sent, 2)
	assert.Equal(t, "a@example.com", f.mail.sent[0].To)
	assert.Equal(t, "b@example.com", f.mail.sent[1].To)
	assert.Equal(t, "quote-Q-0007.pdf", f.mail.sent[0].Attachments[0].Filename)
	assert.Equal(t, "<p>Hello</p><p>See attached</p>", f.mail.sent[0].HTMLBody)
	assert.Len(t, sends.byID, 1)
	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "quotes.quote.sent", e.Subject)
	assert.NotContains(t, fmt.Sprint(e.Payload), "example.com", "never to whom")
}

func TestSendDocument_markedAsSentEmailsNothing(t *testing.T) {
	f, sends := quoteSends(t, 1)

	_, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Manual})

	require.NoError(t, err)
	assert.Empty(t, f.mail.sent)
	assert.Len(t, sends.byID, 1)
}

func TestSendDocument_laterThenByTheScheduler(t *testing.T) {
	f, sends, clock := quoteSendsAt(t, 4)
	at := sendNow.Add(time.Hour)

	snd, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com"}, Subject: "Quote", ScheduledFor: &at})
	require.NoError(t, err)
	assert.True(t, snd.Waiting())
	assert.Empty(t, f.mail.sent, "nothing goes out yet")
	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "quotes.quote.send_scheduled", e.Subject)

	require.NoError(t, f.svc.SendPlannedDocument(context.Background(), appdocuments.SendQuote, "q-7", snd.ID))
	assert.Empty(t, f.mail.sent, "not due yet")

	*clock = at
	require.NoError(t, f.svc.SendPlannedDocument(context.Background(), appdocuments.SendQuote, "q-7", snd.ID))
	require.Len(t, f.mail.sent, 1)
	assert.Equal(t, "a@example.com", f.mail.sent[0].To)
	assert.NotNil(t, sends.byID[snd.ID].SentAt)
	assert.Equal(t, []string{"a@example.com"}, sends.byID[snd.ID].Recipients, "kept: the send is the one record of its email")
}

func TestCancelDocumentSend(t *testing.T) {
	f, sends := quoteSends(t, 2)
	at := sendNow.Add(time.Hour)
	snd, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com"}, Subject: "Quote", ScheduledFor: &at})
	require.NoError(t, err)

	got, err := f.svc.CancelDocumentSend(context.Background(), appdocuments.SendQuote, "q-7", snd.ID)

	require.NoError(t, err)
	assert.NotNil(t, got.CancelledAt)
	assert.False(t, sends.byID[snd.ID].Waiting())
	assert.Equal(t, "quotes.quote.send_cancelled", f.outbox.Events[len(f.outbox.Events)-1].Subject)
}

func TestSendDocument_refused(t *testing.T) {
	cases := map[string]struct {
		id   string
		in   docsend.Request
		want error
	}{
		"draft quote":  {"q-draft", docsend.Request{Method: docsend.Manual}, quotes.ErrQuoteIsDraft},
		"no such":      {"nope", docsend.Request{Method: docsend.Manual}, quotes.ErrQuoteNotFound},
		"no address":   {"q-7", docsend.Request{Method: docsend.Email, Subject: "x"}, docsend.ErrNoRecipient},
		"no subject":   {"q-7", docsend.Request{Method: docsend.Email, Recipients: []string{"a@example.com"}}, docsend.ErrSubject},
		"bad method":   {"q-7", docsend.Request{Method: "fax"}, docsend.ErrMethod},
		"bad address":  {"q-7", docsend.Request{Method: docsend.Email, Recipients: []string{"jan@"}, Subject: "x"}, docsend.ErrInvalidRecipient},
		"past planned": {"q-7", docsend.Request{Method: docsend.Email, Recipients: []string{"a@example.com"}, Subject: "x", ScheduledFor: ptrTime(sendNow.Add(-time.Hour))}, docsend.ErrTime},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, sends := quoteSends(t, 0)
			_, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, tc.id, tc.in)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, f.mail.sent)
			assert.Empty(t, sends.byID)
			assert.Empty(t, f.outbox.Events)
		})
	}
}

func TestSendDocument_aFailedEmailIsKeptAsFailed(t *testing.T) {
	f, sends := quoteSends(t, 2)
	f.mail.err = errors.New("smtp down")

	_, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com"}, Subject: "x"})

	assert.ErrorContains(t, err, "smtp down")
	require.Len(t, sends.byID, 1)
	assert.Equal(t, sendstate.Failed, sends.byID["s-1"].State(sendNow))
	assert.Empty(t, f.outbox.Events, "nothing went")
}

func TestSendDocument_sameKeySendsOnce(t *testing.T) {
	f, sends := quoteSends(t, 3)
	in := docsend.Request{Method: docsend.Email, Recipients: []string{"a@example.com"}, Subject: "x", IdempotencyKey: "click-1"}

	first, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", in)
	require.NoError(t, err)
	again, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", in)

	require.NoError(t, err)
	assert.Len(t, f.mail.sent, 1, "a double click emails once")
	assert.Equal(t, first.ID, again.ID)
	assert.Len(t, sends.byID, 1)
}

func TestSendDocument_keyForAnotherDocumentRefused(t *testing.T) {
	f, _ := quoteSends(t, 2)
	_, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Manual, IdempotencyKey: "k"})
	require.NoError(t, err)

	_, err = f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com"}, Subject: "x", IdempotencyKey: "k"})

	assert.ErrorIs(t, err, docsend.ErrKeyReused)
	assert.Empty(t, f.mail.sent)
}

func TestSendPlannedDocument_twoRunsSendOnce(t *testing.T) {
	f, _, clock := quoteSendsAt(t, 4)
	at := sendNow.Add(time.Hour)
	snd, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Email,
		Recipients: []string{"a@example.com"}, Subject: "Quote", ScheduledFor: &at})
	require.NoError(t, err)
	*clock = at
	f.mail.before = func() {
		f.mail.before = nil
		require.NoError(t, f.svc.SendPlannedDocument(context.Background(), appdocuments.SendQuote, "q-7", snd.ID), "a second run meanwhile")
	}

	require.NoError(t, f.svc.SendPlannedDocument(context.Background(), appdocuments.SendQuote, "q-7", snd.ID))

	assert.Len(t, f.mail.sent, 1)
}

func TestSendDocument_withoutSendsKept(t *testing.T) {
	f := setup(t)
	_, err := f.svc.SendDocument(context.Background(), appdocuments.SendQuote, "q-7", docsend.Request{Method: docsend.Manual})
	assert.ErrorIs(t, err, appdocuments.ErrNoSends)
}

func ptrTime(t time.Time) *time.Time { return &t }

func TestSendDocument_anOrderConfirmation(t *testing.T) {
	sends := newMemSends()
	f := setup(t, func(d *appdocuments.Deps) {
		d.DB, d.OrderSends, d.Now = txDB(t, 2), sends, func() time.Time { return sendNow }
	})

	e, err := f.svc.DocumentEmail(context.Background(), appdocuments.SendOrder, "so-1")
	require.NoError(t, err)
	assert.Equal(t, "Confirmação do pedido CO-1001 de Example Shop B.V.", e.Subject, "in the customer's language")

	_, err = f.svc.SendDocument(context.Background(), appdocuments.SendOrder, "so-1", docsend.Request{Method: docsend.Email,
		Recipients: []string{"jan@example.com"}, Subject: e.Subject, Body: e.Body})

	require.NoError(t, err)
	require.Len(t, f.mail.sent, 1)
	assert.Equal(t, "order-CO-1001.pdf", f.mail.sent[0].Attachments[0].Filename)
	assert.Len(t, sends.byID, 1)
	ev, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "oms.sales_order.sent", ev.Subject)
	_, err = f.svc.SendDocument(context.Background(), appdocuments.SendOrder, "nope", docsend.Request{Method: docsend.Manual})
	assert.ErrorIs(t, err, oms.ErrSalesOrderNotFound)
}
