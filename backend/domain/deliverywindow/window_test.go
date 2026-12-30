package deliverywindow

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

func amsterdam(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Amsterdam")
	require.NoError(t, err)
	return loc
}

func TestNew_needsBothEndsAZoneAndAnOrder(t *testing.T) {
	loc := amsterdam(t)
	start := time.Date(2019, 2, 19, 17, 15, 0, 0, loc)
	end := time.Date(2019, 2, 19, 19, 45, 0, 0, loc)

	w, ok := New(start, end, "expected", "Europe/Amsterdam")
	require.True(t, ok)
	assert.Equal(t, KindExpected, w.Kind)

	_, ok = New(start, time.Time{}, "expected", "Europe/Amsterdam")
	assert.False(t, ok, "only a start")
	_, ok = New(time.Time{}, end, "expected", "Europe/Amsterdam")
	assert.False(t, ok, "only an end")
	_, ok = New(end, start, "expected", "Europe/Amsterdam")
	assert.False(t, ok, "ends before it starts")
	_, ok = New(start, end, "expected", "Mars/Olympus")
	assert.False(t, ok, "unknown zone")
	_, ok = New(start, end, "expected", "")
	assert.False(t, ok, "no zone")

	w, ok = New(start, end, "", "Europe/Amsterdam")
	require.True(t, ok)
	assert.Equal(t, KindEstimated, w.Kind, "a window without a type is only an estimate")
}

func TestShownAt_todayGivesOnlyTheTimes(t *testing.T) {
	loc := amsterdam(t)
	w, ok := New(time.Date(2019, 2, 19, 17, 15, 0, 0, loc), time.Date(2019, 2, 19, 19, 45, 0, 0, loc), "expected", "Europe/Amsterdam")
	require.True(t, ok)

	got, ok := w.ShownAt(time.Date(2019, 2, 19, 9, 0, 0, 0, loc), locale.English)
	require.True(t, ok)
	assert.Equal(t, Shown{From: "17:15", Until: "19:45"}, got)
}

func TestShownAt_anotherDayGivesTheDateInTheLanguage(t *testing.T) {
	loc := amsterdam(t)
	w, _ := New(time.Date(2019, 2, 19, 17, 15, 0, 0, loc), time.Date(2019, 2, 19, 19, 45, 0, 0, loc), "expected", "Europe/Amsterdam")
	evening := time.Date(2019, 2, 18, 21, 0, 0, 0, loc)

	for lang, date := range map[locale.Locale]string{
		locale.English: "Tuesday 19 February", locale.Portuguese: "terça-feira, 19 de fevereiro", locale.Dutch: "dinsdag 19 februari",
	} {
		got, ok := w.ShownAt(evening, lang)
		require.True(t, ok)
		assert.Equal(t, Shown{Date: date, From: "17:15", Until: "19:45"}, got, lang)
	}
}

// "Today" is the delivery address's day, not the server's: 23:30 UTC is
// already the next day in Amsterdam.
func TestShownAt_todayInTheWindowsOwnZone(t *testing.T) {
	loc := amsterdam(t)
	w, _ := New(time.Date(2019, 2, 19, 9, 0, 0, 0, loc), time.Date(2019, 2, 19, 11, 0, 0, 0, loc), "expected", "Europe/Amsterdam")
	got, ok := w.ShownAt(time.Date(2019, 2, 18, 23, 30, 0, 0, time.UTC), locale.English)
	require.True(t, ok)
	assert.Empty(t, got.Date)
}

func TestShownAt_endedWindowIsLeftOut(t *testing.T) {
	loc := amsterdam(t)
	w, _ := New(time.Date(2019, 2, 19, 17, 15, 0, 0, loc), time.Date(2019, 2, 19, 19, 45, 0, 0, loc), "expected", "Europe/Amsterdam")
	_, ok := w.ShownAt(time.Date(2019, 2, 19, 19, 45, 0, 0, loc), locale.English)
	assert.False(t, ok)
	_, ok = w.ShownAt(time.Date(2019, 2, 20, 8, 0, 0, 0, loc), locale.English)
	assert.False(t, ok)
}

// Times read the same on the clock in winter (UTC+1) and summer (UTC+2),
// whatever zone the stored instants come back in.
func TestShownAt_winterAndSummerTime(t *testing.T) {
	winter, _ := New(time.Date(2026, 1, 15, 16, 15, 0, 0, time.UTC), time.Date(2026, 1, 15, 18, 45, 0, 0, time.UTC), "expected", "Europe/Amsterdam")
	got, ok := winter.ShownAt(time.Date(2026, 1, 15, 8, 0, 0, 0, time.UTC), locale.Dutch)
	require.True(t, ok)
	assert.Equal(t, Shown{From: "17:15", Until: "19:45"}, got)

	summer, _ := New(time.Date(2026, 7, 15, 15, 15, 0, 0, time.UTC), time.Date(2026, 7, 15, 17, 45, 0, 0, time.UTC), "expected", "Europe/Amsterdam")
	got, ok = summer.ShownAt(time.Date(2026, 7, 15, 8, 0, 0, 0, time.UTC), locale.Dutch)
	require.True(t, ok)
	assert.Equal(t, Shown{From: "17:15", Until: "19:45"}, got)
}

func TestSame(t *testing.T) {
	loc := amsterdam(t)
	a, _ := New(time.Date(2019, 2, 19, 17, 15, 0, 0, loc), time.Date(2019, 2, 19, 19, 45, 0, 0, loc), "expected", "Europe/Amsterdam")
	b, _ := New(a.Start.UTC(), a.End.UTC(), "expected", "Europe/Amsterdam")
	assert.True(t, a.Same(&b), "same instants, read back in another zone")
	c, _ := New(a.Start, a.End.Add(15*time.Minute), "expected", "Europe/Amsterdam")
	assert.False(t, a.Same(&c))
	d, _ := New(a.Start, a.End, "estimated", "Europe/Amsterdam")
	assert.False(t, a.Same(&d))
	assert.False(t, a.Same(nil))
}
