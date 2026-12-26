package docsend_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/sendstate"
)

var now = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func email() docsend.Request {
	return docsend.Request{Method: docsend.Email, Recipients: []string{" a@example.com ", "", "b@example.com"}, Subject: " Quote 7 ", Body: " Hello "}
}

func TestNew_EmailNowIsClaimedWithItsEmail(t *testing.T) {
	s, err := docsend.New("q-1", email(), "user-1", now)

	require.NoError(t, err)
	assert.Equal(t, "q-1", s.DocumentID)
	assert.Equal(t, docsend.Email, s.Method)
	assert.Nil(t, s.SentAt, "not sent before the email went")
	assert.Equal(t, sendstate.Sending, s.State(now))
	assert.False(t, s.Waiting())
	assert.Equal(t, []string{"a@example.com", "b@example.com"}, s.Recipients, "kept: the one record of the email")
	assert.Equal(t, "user-1", s.CreatedBy)
}

func TestNew_LaterKeepsTheEmail(t *testing.T) {
	in := email()
	at := now.Add(2 * time.Hour)
	in.ScheduledFor = &at

	s, err := docsend.New("q-1", in, "", now)

	require.NoError(t, err)
	assert.True(t, s.Waiting())
	assert.Nil(t, s.SentAt)
	assert.Equal(t, []string{"a@example.com", "b@example.com"}, s.Recipients)
	assert.Equal(t, "Quote 7", s.Subject)
	assert.Equal(t, "Hello", s.Body)
	assert.False(t, s.DueAt(now))
	assert.True(t, s.DueAt(at))

	require.NoError(t, s.Claim(at))
	assert.ErrorIs(t, s.Claim(at), docsend.ErrNotWaiting, "claimed once")
	assert.ErrorIs(t, s.Cancel(at), docsend.ErrNotWaiting, "a claimed email cannot be cancelled")
	s.MarkSent(at)
	assert.False(t, s.Waiting())
	assert.Equal(t, at, *s.SentAt)
	assert.Equal(t, []string{"a@example.com", "b@example.com"}, s.Recipients, "still kept once sent")
	assert.Equal(t, "Quote 7", s.Subject)
}

func TestNew_ManualIsRecordedAsSent(t *testing.T) {
	s, err := docsend.New("q-1", docsend.Request{Method: docsend.Manual}, "", now)

	require.NoError(t, err)
	assert.Equal(t, now, *s.SentAt)
}

func TestNew_Refused(t *testing.T) {
	past, far := now.Add(-time.Minute), now.Add(366*24*time.Hour)
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = strings.Repeat("x", i+1) + "@example.com"
	}
	with := func(f func(*docsend.Request)) docsend.Request { r := email(); f(&r); return r }
	cases := []struct {
		name string
		in   docsend.Request
		want error
	}{
		{"no method", docsend.Request{}, docsend.ErrMethod},
		{"no address", with(func(r *docsend.Request) { r.Recipients = []string{" "} }), docsend.ErrNoRecipient},
		{"bad address", with(func(r *docsend.Request) { r.Recipients = []string{"Jan <a@example.com>"} }), docsend.ErrInvalidRecipient},
		{"address twice", with(func(r *docsend.Request) { r.Recipients = []string{"a@example.com", "A@example.com"} }), docsend.ErrInvalidRecipient},
		{"too many", with(func(r *docsend.Request) { r.Recipients = eleven }), docsend.ErrTooManyRecipients},
		{"no subject", with(func(r *docsend.Request) { r.Subject = " " }), docsend.ErrSubject},
		{"two-line subject", with(func(r *docsend.Request) { r.Subject = "a\nb" }), docsend.ErrSubject},
		{"long message", with(func(r *docsend.Request) { r.Body = strings.Repeat("x", docsend.MaxMessage+1) }), docsend.ErrMessageTooLong},
		{"planned in the past", with(func(r *docsend.Request) { r.ScheduledFor = &past }), docsend.ErrTime},
		{"planned too far", with(func(r *docsend.Request) { r.ScheduledFor = &far }), docsend.ErrTime},
		{"manual planned", docsend.Request{Method: docsend.Manual, ScheduledFor: &far}, docsend.ErrTime},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := docsend.New("q-1", tc.in, "", now)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestNew_EmailNowCanFail(t *testing.T) {
	s, err := docsend.New("q-1", email(), "user-1", now)
	require.NoError(t, err)

	s.MarkFailed(now, errors.New("550 mailbox\nunavailable"))

	assert.Equal(t, sendstate.Failed, s.State(now))
	assert.Nil(t, s.SentAt)
	assert.Equal(t, "550 mailbox unavailable", s.Error, "why, on one line")
	assert.NotEmpty(t, s.Recipients, "a failed email is kept")
}

func TestNew_EmailNowKeepsItsEmailOnceSent(t *testing.T) {
	s, err := docsend.New("q-1", email(), "user-1", now)
	require.NoError(t, err)
	require.NotEmpty(t, s.Recipients, "kept while it goes")

	s.MarkSent(now)

	assert.NotEmpty(t, s.Recipients, "the send is the one record of its email")
	assert.NotEmpty(t, s.Subject)
}

func TestNew_KeepsItsKey(t *testing.T) {
	in := email()
	in.IdempotencyKey = " k-1 "
	s, err := docsend.New("q-1", in, "", now)
	require.NoError(t, err)
	assert.Equal(t, "k-1", s.IdempotencyKey)

	in.IdempotencyKey = "a b"
	_, err = docsend.New("q-1", in, "", now)
	assert.ErrorIs(t, err, docsend.ErrKey)
}

func TestSend_SameAs(t *testing.T) {
	s, err := docsend.New("q-1", email(), "", now)
	require.NoError(t, err)

	assert.True(t, s.SameAs(docsend.Send{DocumentID: "q-1", Method: docsend.Email}))
	assert.False(t, s.SameAs(docsend.Send{DocumentID: "q-2", Method: docsend.Email}))
	assert.False(t, s.SameAs(docsend.Send{DocumentID: "q-1", Method: docsend.Manual}))
}

func TestCancel(t *testing.T) {
	in := email()
	at := now.Add(time.Hour)
	in.ScheduledFor = &at
	s, err := docsend.New("q-1", in, "", now)
	require.NoError(t, err)

	require.NoError(t, s.Cancel(now))
	assert.Equal(t, now, *s.CancelledAt)
	assert.Nil(t, s.Recipients)
	assert.ErrorIs(t, s.Cancel(now), docsend.ErrNotWaiting)
}

func TestLastSent(t *testing.T) {
	a, b := now.Add(-time.Hour), now
	assert.Nil(t, docsend.LastSent(nil))
	assert.Equal(t, b, *docsend.LastSent([]docsend.Send{{SentAt: &b}, {}, {SentAt: &a}}))
}

func TestNew_OnlineByEmailOnly(t *testing.T) {
	in := email()
	in.Online = true
	s, err := docsend.New("q-1", in, "", now)
	require.NoError(t, err)
	assert.True(t, s.Online)

	_, err = docsend.New("q-1", docsend.Request{Method: docsend.Manual, Online: true}, "", now)
	assert.ErrorIs(t, err, docsend.ErrOnlineByEmail)
}
