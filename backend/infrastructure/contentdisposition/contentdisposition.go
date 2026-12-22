// Package contentdisposition writes a Content-Disposition header (RFC 6266)
// that names a file: filename* carries the name in UTF-8 (RFC 5987), so
// accents survive, and filename an ASCII stand-in for readers that know
// no better. Email attachments name their files the same way (RFC 2231).
package contentdisposition

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Format is disposition ("inline", "attachment") naming the file name.
func Format(disposition, name string) string {
	return fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, disposition, ASCII(name), encode(name))
}

// ASCII is name in ASCII: accents dropped from their letters, other
// characters outside ASCII left out, and quotes and backslashes (which a
// quoted header value would have to escape) as "_". A name with nothing
// left before its extension is "file".
func ASCII(name string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(name) {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('_')
		case r > unicode.MaxASCII || unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	ext := path.Ext(s)
	if strings.Trim(strings.TrimSuffix(s, ext), " .-_") == "" {
		return "file" + ext
	}
	return s
}

// encode is s percent-encoded as RFC 5987's value-chars: every byte but
// the attr-chars.
func encode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x80 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$&+-.^_`|~", c) >= 0) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}
