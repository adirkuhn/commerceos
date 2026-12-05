package sendstate_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/sendstate"
)

var now = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := now.Add(d); return &t }

func TestOf(t *testing.T) {
	cases := map[string]struct {
		in   sendstate.Times
		want sendstate.State
	}{
		"planned":                {sendstate.Times{Scheduled: at(time.Hour)}, sendstate.Planned},
		"sending":                {sendstate.Times{Claimed: at(-time.Minute)}, sendstate.Sending},
		"planned, being sent":    {sendstate.Times{Scheduled: at(-time.Hour), Claimed: at(-time.Minute)}, sendstate.Sending},
		"claim never ended":      {sendstate.Times{Claimed: at(-sendstate.StuckAfter - time.Second)}, sendstate.Unknown},
		"claim at the very edge": {sendstate.Times{Claimed: at(-sendstate.StuckAfter)}, sendstate.Sending},
		"sent":                   {sendstate.Times{Claimed: at(-time.Hour), Sent: at(-time.Hour)}, sendstate.Sent},
		"marked as sent":         {sendstate.Times{Sent: at(-time.Hour)}, sendstate.Sent},
		"failed":                 {sendstate.Times{Claimed: at(-time.Hour), Failed: at(-time.Hour)}, sendstate.Failed},
		"cancelled":              {sendstate.Times{Scheduled: at(time.Hour), Cancelled: at(-time.Minute)}, sendstate.Cancelled},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, sendstate.Of(tc.in, now))
		})
	}
}

func TestTimes_Waiting(t *testing.T) {
	assert.True(t, sendstate.Times{Scheduled: at(time.Hour)}.Waiting())
	assert.False(t, sendstate.Times{Scheduled: at(-time.Hour), Claimed: at(-time.Minute)}.Waiting(), "a claimed email is taken")
	assert.False(t, sendstate.Times{Scheduled: at(time.Hour), Cancelled: at(0)}.Waiting())
	assert.False(t, sendstate.Times{Sent: at(0)}.Waiting())
}

func TestTimes_Sending(t *testing.T) {
	assert.True(t, sendstate.Times{Claimed: at(-time.Hour)}.Sending(), "a stuck claim is still not ended")
	assert.False(t, sendstate.Times{Claimed: at(-time.Hour), Sent: at(0)}.Sending())
	assert.False(t, sendstate.Times{Claimed: at(-time.Hour), Failed: at(0)}.Sending())
	assert.False(t, sendstate.Times{Scheduled: at(time.Hour)}.Sending())
}

func TestCleanKey(t *testing.T) {
	k, ok := sendstate.CleanKey("  0b6c2f1e-3a7d-4c55-9a1b-1d2e3f4a5b6c  ")
	assert.True(t, ok)
	assert.Equal(t, "0b6c2f1e-3a7d-4c55-9a1b-1d2e3f4a5b6c", k)

	k, ok = sendstate.CleanKey("")
	assert.True(t, ok, "no key is allowed")
	assert.Empty(t, k)

	for _, bad := range []string{strings.Repeat("a", sendstate.MaxKey+1), "a\nb", "naïve", "a b"} {
		_, ok := sendstate.CleanKey(bad)
		assert.False(t, ok, bad)
	}
}

func TestKeyFor(t *testing.T) {
	assert.Equal(t, "k1:doc-9", sendstate.KeyFor("k1", "doc-9"))
	assert.Empty(t, sendstate.KeyFor("", "doc-9"), "no key, none per document")
	long := strings.Repeat("k", sendstate.MaxKey)
	got := sendstate.KeyFor(long, "doc-9")
	assert.LessOrEqual(t, len(got), sendstate.MaxKey)
	assert.NotEqual(t, got, sendstate.KeyFor(long, "doc-10"), "documents keep apart")
	assert.Equal(t, got, sendstate.KeyFor(long, "doc-9"), "the same action and document give the same key")
}
