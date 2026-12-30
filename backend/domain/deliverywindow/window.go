// Package deliverywindow is the time a carrier expects to deliver a parcel
// (#387): a start and an end in the delivery address's own time zone.
package deliverywindow

import (
	"time"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// Kind says how sure the carrier is: MyParcel's delivery_moment_type.
type Kind string

const (
	KindExpected  Kind = "expected"
	KindEstimated Kind = "estimated"
)

// Window is when a parcel is expected. TimeZone is the delivery address's
// zone the carrier gave (e.g. Europe/Amsterdam): the times are written,
// "today" is decided and "ended" is judged in it -- never the shop's or
// the server's zone.
type Window struct {
	Start, End time.Time
	Kind       Kind
	TimeZone   string
}

// New is a window from start to end in zone; false when either end is
// missing, it ends before it starts or zone is unknown. An unknown or
// missing type counts as an estimate: it is never told as more certain
// than it is.
func New(start, end time.Time, kind, zone string) (Window, bool) {
	if start.IsZero() || end.IsZero() || end.Before(start) || zone == "" {
		return Window{}, false
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return Window{}, false
	}
	k := Kind(kind)
	if k != KindExpected {
		k = KindEstimated
	}
	return Window{Start: start.In(loc), End: end.In(loc), Kind: k, TimeZone: zone}, true
}

func (w Window) location() *time.Location {
	if loc, err := time.LoadLocation(w.TimeZone); err == nil {
		return loc
	}
	return time.UTC
}

// Same reports whether o is this window: the same instants, type and zone.
func (w Window) Same(o *Window) bool {
	return o != nil && w.Start.Equal(o.Start) && w.End.Equal(o.End) && w.Kind == o.Kind && w.TimeZone == o.TimeZone
}

// Ended reports whether the window is over at now.
func (w Window) Ended(now time.Time) bool { return !now.Before(w.End) }

// Shown is what a message says about a window: its day written out (""
// when it is today) and its times.
type Shown struct {
	Date, From, Until string
}

// ShownAt is w as a message written at now in lang says it; false once it
// has ended.
func (w Window) ShownAt(now time.Time, lang locale.Locale) (Shown, bool) {
	if w.Ended(now) {
		return Shown{}, false
	}
	loc := w.location()
	start, end, today := w.Start.In(loc), w.End.In(loc), now.In(loc)
	out := Shown{From: start.Format("15:04"), Until: end.Format("15:04")}
	if y, m, d := start.Date(); y != today.Year() || m != today.Month() || d != today.Day() {
		out.Date = lang.FormatDayDate(start)
	}
	return out, true
}
