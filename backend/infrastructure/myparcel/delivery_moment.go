package myparcel

import (
	"encoding/json"
	"time"

	"github.com/adirkuhn/commerceos/domain/deliverywindow"
)

// deliveryMomentQuery asks GET /tracktraces for the expected delivery
// time (#387): developer.myparcel.nl/api-reference/06.shipments.html.
const deliveryMomentQuery = "?extra_info=delivery_moment"

// momentPoint is one end of a delivery_moment: a wall-clock date in its
// own zone, e.g. {"date":"2019-02-19 17:15:00.000000","timezone_type":3,
// "timezone":"Europe/Amsterdam"}.
type momentPoint struct {
	Date     string `json:"date"`
	TimeZone string `json:"timezone"`
}

type deliveryMoment struct {
	Start *momentPoint `json:"start"`
	End   *momentPoint `json:"end"`
}

var momentLayouts = []string{"2006-01-02 15:04:05.000000", "2006-01-02 15:04:05"}

// parseDeliveryWindow reads a tracktrace's delivery_moment (raw, as the
// API may send null, [] or nothing at all) and delivery_moment_type. Nil
// when there is no full, well-formed window: that is never an error.
func parseDeliveryWindow(raw json.RawMessage, kind string) *deliverywindow.Window {
	if len(raw) == 0 {
		return nil
	}
	var m deliveryMoment
	if err := json.Unmarshal(raw, &m); err != nil || m.Start == nil || m.End == nil {
		return nil
	}
	start, ok := m.Start.at()
	if !ok {
		return nil
	}
	end, ok := m.End.at()
	if !ok {
		return nil
	}
	w, ok := deliverywindow.New(start, end, kind, m.Start.TimeZone)
	if !ok {
		return nil
	}
	return &w
}

func (p momentPoint) at() (time.Time, bool) {
	loc, err := time.LoadLocation(p.TimeZone)
	if p.TimeZone == "" || err != nil {
		return time.Time{}, false
	}
	for _, layout := range momentLayouts {
		if t, err := time.ParseInLocation(layout, p.Date, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
