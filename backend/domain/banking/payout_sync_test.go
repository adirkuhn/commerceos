package banking

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func day(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

func TestPayoutSync_Window(t *testing.T) {
	s := PayoutSync{SyncFrom: day(1)}
	from, to, ok := s.Window(day(20))
	assert.True(t, ok)
	assert.Equal(t, day(1), from, "the first report starts on the day picked")
	assert.Equal(t, day(20), to)

	synced := day(20)
	s.SyncedTo = &synced
	from, to, ok = s.Window(day(25))
	assert.True(t, ok)
	assert.Equal(t, day(13), from, "a week back, for payouts settled late")
	assert.Equal(t, day(25), to)

	_, _, ok = s.Window(day(20))
	assert.False(t, ok, "nothing new")

	long := PayoutSync{SyncFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	from, to, ok = long.Window(day(20))
	assert.True(t, ok)
	assert.Equal(t, from.Add(payoutWindow), to, "a long backfill goes in parts")
}

func TestPayoutSync_Due(t *testing.T) {
	now := day(10)
	assert.True(t, PayoutSync{}.Due(now), "never synced")
	last := now.Add(-time.Hour)
	s := PayoutSync{LastSyncedAt: &last}
	assert.False(t, s.Due(now), "synced an hour ago")
	assert.True(t, s.Due(last.Add(payoutSyncEvery)), "a day later")
	s.PendingRunID = "frr_1"
	assert.True(t, s.Due(now), "a report being made is asked for")
	s.PendingRunID, s.Behind = "", true
	assert.True(t, s.Due(now), "behind on a backfill")
}

func TestPayoutSync_FinishedAndFailed(t *testing.T) {
	now := day(10)
	s := PayoutSync{SyncFrom: day(1)}
	s.Started("frr_1", day(1), day(9))
	s.Failed(now, ErrPayoutSyncReport.Code())
	assert.Empty(t, s.PendingRunID, "asked for again")
	assert.Equal(t, now.Add(time.Hour), *s.NextAttemptAt)
	assert.False(t, s.Due(now.Add(30*time.Minute)), "waits its backoff")
	s.Failed(now, ErrPayoutSyncReport.Code())
	assert.Equal(t, now.Add(2*time.Hour), *s.NextAttemptAt, "doubling")
	for i := 0; i < 10; i++ {
		s.Failed(now, ErrPayoutSyncReport.Code())
	}
	assert.Equal(t, now.Add(24*time.Hour), *s.NextAttemptAt, "at most a day")

	s.Started("frr_2", day(1), day(9))
	s.Finished(now)
	assert.False(t, s.Behind)
	assert.Equal(t, day(9), *s.SyncedTo)
	assert.Empty(t, s.LastErrorCode)
	assert.Zero(t, s.Failures)
	assert.Nil(t, s.NextAttemptAt)
	assert.Equal(t, now, *s.LastSyncedAt)

	s.Started("frr_3", day(1), day(1).Add(payoutWindow))
	s.Finished(now)
	assert.True(t, s.Behind, "cut at a month: more follows")
	assert.True(t, s.Due(now))
}
