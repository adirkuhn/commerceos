package myparcel

import (
	"encoding/json"
	"strconv"
)

// parseEventCode is a tracktrace's `code` as text: a string as given, a
// number written out, anything else (missing, null, an object) empty.
func parseEventCode(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		if _, err := strconv.ParseFloat(n.String(), 64); err == nil {
			return n.String()
		}
	}
	return ""
}
