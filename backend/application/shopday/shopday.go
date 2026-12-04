// Package shopday answers "what date is it for this shop", so checks such
// as "a payment cannot be dated in the future" agree with the calendar the
// shop works in. At 00:30 in Amsterdam the shop is on the new day while
// UTC is still on the previous one; comparing a browser's date against the
// UTC date refused a payment dated today.
package shopday

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/settings"
)

// Settings reads the current tenant's settings.
type Settings interface {
	Get(ctx context.Context) (*settings.TenantSettings, error)
}

// Today is now's calendar date in the shop's timezone, as UTC midnight (the
// form DATE columns are compared against). Without a settings reader, or
// for a shop that never chose a timezone, it is the UTC date.
func Today(ctx context.Context, s Settings, now time.Time) (time.Time, error) {
	if s == nil {
		return settings.TenantSettings{}.Today(now), nil
	}
	ts, err := s.Get(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if ts == nil {
		return settings.TenantSettings{}.Today(now), nil
	}
	return ts.Today(now), nil
}

// Now is now on the shop's clock: the same instant, in the shop's
// timezone, so its calendar date (t.Date()) is the shop's day while it
// still serves as a timestamp. Without a settings reader, or for a shop
// that never chose a timezone, it is UTC.
func Now(ctx context.Context, s Settings, now time.Time) (time.Time, error) {
	if s == nil {
		return now.UTC(), nil
	}
	ts, err := s.Get(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if ts == nil {
		return now.UTC(), nil
	}
	return now.In(ts.ReportingLocation()), nil
}
