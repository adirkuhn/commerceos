package oms

import (
	"strings"
	"unicode/utf8"
)

// MaxChannelReference is the longest channel reference a line keeps (Bol's
// offer reference is at most 100 characters).
const MaxChannelReference = 100

// NormalizeChannelReference is a channel's reference as a line keeps it:
// trimmed, and cut to MaxChannelReference characters.
func NormalizeChannelReference(ref string) string {
	ref = strings.TrimSpace(ref)
	if utf8.RuneCountInString(ref) <= MaxChannelReference {
		return ref
	}
	return strings.TrimSpace(string([]rune(ref)[:MaxChannelReference]))
}
