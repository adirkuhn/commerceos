package myparcel

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/tracking"
)

// eventTimeZone is the zone of the tracktrace's event times, which come
// without one: Amsterdam local time, checked against our own webhooks
// (#407: an A01 at 11:45:42 came with our code-2 webhook at 10:45 UTC).
var eventTimeZone = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		return time.UTC
	}
	return loc
}()

// rawEvent is one tracktrace event, raw so no single odd field fails the
// status: the current event (top level) and each history entry have this
// shape.
type rawEvent struct {
	Code        json.RawMessage `json:"code"`
	Status      json.RawMessage `json:"status"`
	Description *string         `json:"description"`
	Time        *string         `json:"time"`
	Location    json.RawMessage `json:"location"`
}

// rawLocation is MyParcel's location: every field may be missing or null.
type rawLocation struct {
	Name         *string `json:"name"`
	Street       *string `json:"street"`
	Number       *string `json:"number"`
	NumberSuffix *string `json:"number_suffix"`
	PostalCode   *string `json:"postal_code"`
	City         *string `json:"city"`
	CC           *string `json:"cc"`
}

// parseCarrierEvents is the current event (status is the top level's
// status.current: its own `status` is the summary object) followed by the
// history, newest first as MyParcel sends it. An event without a code or
// a readable time is left out; anything else odd is empty.
func parseCarrierEvents(current rawEvent, currentStatus int, history json.RawMessage) []tracking.Event {
	var out []tracking.Event
	if e, ok := toEvent(current, currentStatus); ok {
		out = append(out, e)
	}
	var entries []json.RawMessage
	if json.Unmarshal(history, &entries) != nil {
		return out
	}
	for _, raw := range entries {
		var r rawEvent
		if json.Unmarshal(raw, &r) != nil {
			continue
		}
		status, _ := parseInt(r.Status)
		if e, ok := toEvent(r, status); ok {
			out = append(out, e)
		}
	}
	return out
}

func toEvent(r rawEvent, status int) (tracking.Event, bool) {
	code := parseEventCode(r.Code)
	if code == "" || r.Time == nil {
		return tracking.Event{}, false
	}
	at, err := time.ParseInLocation(time.DateTime, strings.TrimSpace(*r.Time), eventTimeZone)
	if err != nil {
		return tracking.Event{}, false
	}
	e := tracking.Event{Code: code, Status: status, Description: text(r.Description), At: at}
	if loc := parseLocation(r.Location); loc != nil {
		e.Place = loc.Name
	}
	return e, true
}

// parseLocation is a location object, nil for anything else (null, a
// list, a string) or one without a single field.
func parseLocation(raw json.RawMessage) *tracking.Address {
	var l rawLocation
	if len(raw) == 0 || json.Unmarshal(raw, &l) != nil {
		return nil
	}
	a := tracking.Address{
		Name: text(l.Name), Street: text(l.Street), Number: text(l.Number), NumberSuffix: text(l.NumberSuffix),
		PostalCode: text(l.PostalCode), City: text(l.City), Country: text(l.CC),
	}
	if a == (tracking.Address{}) {
		return nil
	}
	return &a
}

// parseInt reads a number, or a number written as text.
func parseInt(raw json.RawMessage) (int, bool) {
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n, true
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return n, true
		}
	}
	return 0, false
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}
