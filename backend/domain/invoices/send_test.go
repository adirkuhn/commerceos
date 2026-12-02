package invoices_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

var sendNow = time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)

func emailRequest() invoices.SendRequest {
	return invoices.SendRequest{Method: invoices.SendEmail, Recipients: []string{" billing@example.com ", "jan@example.com"},
		Subject: " Invoice {invoice_number} ", Body: "Hello", AttachUBL: true}
}

func TestNewSend_EmailNowIsSentAndKeepsNoEmail(t *testing.T) {
	s, err := invoices.NewSend("inv-1", emailRequest(), "user-1", sendNow)

	require.NoError(t, err)
	assert.Equal(t, invoices.SendEmail, s.Method)
	assert.True(t, s.AttachUBL)
	require.NotNil(t, s.SentAt)
	assert.Equal(t, sendNow, *s.SentAt)
	assert.False(t, s.Waiting())
	assert.Empty(t, s.Recipients, "an email sent at once is not kept")
	assert.Empty(t, s.Subject)
	assert.Empty(t, s.Body)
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

	s.MarkSent(at)
	assert.False(t, s.Waiting())
	assert.Equal(t, at, *s.SentAt)
	assert.Empty(t, s.Recipients, "once sent the email is not kept")
	assert.Empty(t, s.Body)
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
