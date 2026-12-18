package invoices_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/sendstate"
)

var sendNow = time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)

func emailRequest() invoices.SendRequest {
	return invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{" billing@example.com ", "jan@example.com"},
		Subject: " Invoice {invoice_number} ", Body: "Hello", AttachUBL: true}
}

func TestNewSend_EmailNowIsClaimedAndKeepsItsEmail(t *testing.T) {
	s, err := invoices.NewSend("inv-1", emailRequest(), "user-1", sendNow)

	require.NoError(t, err)
	assert.Equal(t, invoices.SendEmail, s.Method)
	assert.True(t, s.AttachUBL)
	assert.Nil(t, s.SentAt, "not sent before the email went")
	require.NotNil(t, s.ClaimedAt)
	assert.Equal(t, sendstate.Sending, s.State(sendNow))
	assert.False(t, s.Waiting())
	assert.Equal(t, []string{"billing@example.com", "jan@example.com"}, s.Recipients, "the email is its own record")
	assert.Equal(t, "Invoice {invoice_number}", s.Subject)
	assert.Equal(t, "Hello", s.Body)

	s.MarkSent(sendNow.Add(time.Second))
	assert.Equal(t, sendstate.Sent, s.State(sendNow))
	assert.Equal(t, sendNow.Add(time.Second), *s.SentAt)
	assert.Equal(t, []string{"billing@example.com", "jan@example.com"}, s.Recipients, "kept once sent")
}

func TestSend_AsSentKeepsTheFilledInText(t *testing.T) {
	s, err := invoices.NewSend("inv-1", emailRequest(), "user-1", sendNow)
	require.NoError(t, err)

	s.AsSent("Invoice 2026-0001", "Hello Example Supplies B.V.")

	assert.Equal(t, "Invoice 2026-0001", s.Subject)
	assert.Equal(t, "Hello Example Supplies B.V.", s.Body)
}

func TestNewSend_EmailNowCanFail(t *testing.T) {
	s, err := invoices.NewSend("inv-1", emailRequest(), "user-1", sendNow)
	require.NoError(t, err)

	s.MarkFailed(sendNow, errors.New("smtp.Client.Send: 550 5.1.1 mailbox unavailable"))

	assert.Equal(t, sendstate.Failed, s.State(sendNow))
	assert.Nil(t, s.SentAt)
	assert.Equal(t, "smtp.Client.Send: 550 5.1.1 mailbox unavailable", s.Error, "why, shown with it")
}

func TestSend_FailReasonKeepsNoSecretsAndStaysShort(t *testing.T) {
	assert.Equal(t, "dial tcp: lookup smtp://***@mail.example.com: no such host",
		invoices.FailReason(errors.New("dial tcp: lookup smtp://shop:hunter2@mail.example.com: no such host")), "credentials in an address are dropped")
	assert.Equal(t, "535 5.7.8 authentication failed", invoices.FailReason(errors.New("535 5.7.8\n  authentication   failed")))
	assert.Equal(t, "line one line two", invoices.FailReason(errors.New("line one\nline two")))
	long := invoices.FailReason(errors.New(strings.Repeat("é", 2000)))
	assert.Equal(t, invoices.MaxFailReason, len([]rune(long)))
	assert.True(t, strings.HasSuffix(long, "…"))
	assert.Empty(t, invoices.FailReason(nil))
}

func TestNewSend_KeepsItsKey(t *testing.T) {
	in := emailRequest()
	in.IdempotencyKey = " k-1 "

	s, err := invoices.NewSend("inv-1", in, "user-1", sendNow)

	require.NoError(t, err)
	assert.Equal(t, "k-1", s.IdempotencyKey)

	in.IdempotencyKey = "a b"
	_, err = invoices.NewSend("inv-1", in, "user-1", sendNow)
	assert.ErrorIs(t, err, invoices.ErrSendKey)
}

func TestSend_SameAs(t *testing.T) {
	s, err := invoices.NewSend("inv-1", emailRequest(), "user-1", sendNow)
	require.NoError(t, err)

	assert.True(t, s.SameAs(invoices.Send{InvoiceID: "inv-1", Method: invoices.SendEmail}))
	assert.False(t, s.SameAs(invoices.Send{InvoiceID: "inv-2", Method: invoices.SendEmail}), "a key names one invoice")
	assert.False(t, s.SameAs(invoices.Send{InvoiceID: "inv-1", Method: invoices.SendManual}))
}

func TestSend_ClaimPlanned(t *testing.T) {
	in := emailRequest()
	at := sendNow.Add(time.Hour)
	in.ScheduledFor = &at
	s, err := invoices.NewSend("inv-1", in, "user-1", sendNow)
	require.NoError(t, err)

	assert.ErrorIs(t, s.Claim(sendNow), invoices.ErrSendNotWaiting, "not its time yet")
	require.NoError(t, s.Claim(at))
	assert.Equal(t, sendstate.Sending, s.State(at))
	assert.Equal(t, []string{"billing@example.com", "jan@example.com"}, s.Recipients, "kept until it went")
	assert.ErrorIs(t, s.Claim(at), invoices.ErrSendNotWaiting, "claimed once")
	assert.ErrorIs(t, s.Cancel(at), invoices.ErrSendNotWaiting, "a claimed email cannot be cancelled")

	s.MarkFailed(at, errors.New("smtp down"))
	assert.Equal(t, []string{"billing@example.com", "jan@example.com"}, s.Recipients, "a failed email is kept")
}

func TestNewSend_LaterKeepsTheEmailUntilSent(t *testing.T) {
	in := emailRequest()
	at := sendNow.Add(2 * time.Hour)
	in.ScheduledFor = &at

	s, err := invoices.NewSend("inv-1", in, "user-1", sendNow)

	require.NoError(t, err)
	assert.Nil(t, s.SentAt)
	assert.True(t, s.Waiting())
	assert.Equal(t, []string{"billing@example.com", "jan@example.com"}, s.Recipients)
	assert.Equal(t, "Invoice {invoice_number}", s.Subject)
	assert.False(t, s.DueAt(sendNow))
	assert.True(t, s.DueAt(at))

	require.NoError(t, s.Claim(at))
	s.MarkSent(at)
	assert.False(t, s.Waiting())
	assert.Equal(t, at, *s.SentAt)
	assert.Equal(t, []string{"billing@example.com", "jan@example.com"}, s.Recipients, "kept once sent")
	assert.Equal(t, "Hello", s.Body)
}

func TestNewSend_ManualIsRecordedAsSent(t *testing.T) {
	s, err := invoices.NewSend("inv-1", invoices.SendRequest{Method: invoices.SendManual}, "user-1", sendNow)

	require.NoError(t, err)
	assert.Equal(t, sendNow, *s.SentAt)
}

func TestNewSend_Refused(t *testing.T) {
	past, far := sendNow.Add(-time.Minute), sendNow.AddDate(1, 0, 1)
	many := make([]string, invoices.MaxSendRecipients+1)
	for i := range many {
		many[i] = "a" + strings.Repeat("x", i) + "@example.com"
	}
	cases := map[string]struct {
		change func(*invoices.SendRequest)
		want   error
	}{
		"unknown method":    {func(r *invoices.SendRequest) { r.Method = "fax" }, invoices.ErrSendMethod},
		"no recipient":      {func(r *invoices.SendRequest) { r.Recipients = []string{" "} }, invoices.ErrSendNoRecipient},
		"bad recipient":     {func(r *invoices.SendRequest) { r.Recipients = []string{"Jan <jan@example.com>"} }, invoices.ErrSendInvalidRecipient},
		"same twice":        {func(r *invoices.SendRequest) { r.Recipients = []string{"a@example.com", "A@example.com"} }, invoices.ErrSendInvalidRecipient},
		"too many":          {func(r *invoices.SendRequest) { r.Recipients = many }, invoices.ErrSendTooManyRecipients},
		"no subject":        {func(r *invoices.SendRequest) { r.Subject = " " }, invoices.ErrSendSubject},
		"two-line subject":  {func(r *invoices.SendRequest) { r.Subject = "a\nb" }, invoices.ErrSendSubject},
		"long message":      {func(r *invoices.SendRequest) { r.Body = strings.Repeat("x", invoices.MaxSendMessage+1) }, invoices.ErrSendMessageTooLong},
		"in the past":       {func(r *invoices.SendRequest) { r.ScheduledFor = &past }, invoices.ErrSendTime},
		"over a year ahead": {func(r *invoices.SendRequest) { r.ScheduledFor = &far }, invoices.ErrSendTime},
		"manual later":      {func(r *invoices.SendRequest) { r.Method, r.ScheduledFor = invoices.SendManual, &far }, invoices.ErrSendTime},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := emailRequest()
			tc.change(&in)
			_, err := invoices.NewSend("inv-1", in, "user-1", sendNow)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestSend_Cancel(t *testing.T) {
	in := emailRequest()
	at := sendNow.Add(time.Hour)
	in.ScheduledFor = &at
	s, err := invoices.NewSend("inv-1", in, "user-1", sendNow)
	require.NoError(t, err)

	require.NoError(t, s.Cancel(sendNow))
	assert.False(t, s.Waiting())
	assert.Empty(t, s.Recipients)
	assert.ErrorIs(t, s.Cancel(sendNow), invoices.ErrSendNotWaiting)

	sent, _ := invoices.NewSend("inv-1", emailRequest(), "user-1", sendNow)
	assert.ErrorIs(t, sent.Cancel(sendNow), invoices.ErrSendNotWaiting)
}

func TestCanSend(t *testing.T) {
	assert.NoError(t, issued().CanSend())
	assert.ErrorIs(t, draft(line("a", 1000, 100, 0)).CanSend(), invoices.ErrNotIssued)
	assert.ErrorIs(t, external().CanSend(), invoices.ErrExternalNotHere)
}

func TestLastSent(t *testing.T) {
	later := sendNow.Add(time.Hour)
	waiting := sendNow.Add(48 * time.Hour)
	got := invoices.LastSent([]invoices.Send{{SentAt: &sendNow}, {ScheduledFor: &waiting}, {SentAt: &later}})
	assert.Equal(t, later, *got)
	assert.Nil(t, invoices.LastSent(nil))
}
