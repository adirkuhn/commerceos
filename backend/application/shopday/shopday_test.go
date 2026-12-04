package shopday_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/shopday"
	"github.com/adirkuhn/commerceos/domain/settings"
)

type fakeSettings struct {
	s   *settings.TenantSettings
	err error
}

func (f fakeSettings) Get(context.Context) (*settings.TenantSettings, error) { return f.s, f.err }

// 23:30 UTC on 4 Dec is already 5 Dec in Amsterdam.
var lateEvening = time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC)

func TestToday_uses_the_shop_timezone(t *testing.T) {
	got, err := shopday.Today(context.Background(), fakeSettings{s: &settings.TenantSettings{Timezone: "Europe/Amsterdam"}}, lateEvening)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), got)
}

func TestToday_without_a_timezone_is_the_UTC_date(t *testing.T) {
	got, err := shopday.Today(context.Background(), fakeSettings{s: &settings.TenantSettings{}}, lateEvening)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), got)
}

func TestToday_without_a_settings_reader_is_the_UTC_date(t *testing.T) {
	got, err := shopday.Today(context.Background(), nil, lateEvening)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), got)
}

func TestToday_passes_on_a_settings_error(t *testing.T) {
	boom := errors.New("boom")
	_, err := shopday.Today(context.Background(), fakeSettings{err: boom}, lateEvening)
	assert.ErrorIs(t, err, boom)
}

func TestNow_is_the_same_instant_on_the_shops_clock(t *testing.T) {
	got, err := shopday.Now(context.Background(), fakeSettings{s: &settings.TenantSettings{Timezone: "Europe/Amsterdam"}}, lateEvening)
	require.NoError(t, err)
	assert.True(t, got.Equal(lateEvening), "the same moment")
	y, m, d := got.Date()
	assert.Equal(t, []int{2026, 12, 5}, []int{y, int(m), d}, "its calendar date is the shop's")
}

func TestNow_without_a_timezone_is_UTC(t *testing.T) {
	got, err := shopday.Now(context.Background(), nil, lateEvening)
	require.NoError(t, err)
	assert.Equal(t, time.UTC, got.Location())
}
