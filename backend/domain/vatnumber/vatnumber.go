// Package vatnumber is how a VAT identification number is written and
// compared, however it was typed or read: "nl 1234.56.789.b01" is
// NL123456789B01. Every place that stores or compares VAT numbers goes
// through it, so two ways of writing one number never make two.
package vatnumber

import "strings"

// Normalize is a VAT number as stored: upper case, with everything but
// letters and digits (spaces, dots, dashes, slashes) left out. The
// database's party_key() is the same, for the indexes it looks them up by.
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Key is a VAT number as it compares: Normalize, or "" for what is too
// short or has no digit to be one (n/a, a dash, a zero).
func Key(s string) string {
	v := Normalize(s)
	if len(v) < 8 || strings.IndexFunc(v, func(r rune) bool { return r >= '0' && r <= '9' }) < 0 {
		return ""
	}
	return v
}

// Same tells whether a and b are one VAT number. Never for no number.
func Same(a, b string) bool {
	k := Key(a)
	return k != "" && k == Key(b)
}
