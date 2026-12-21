package incoming

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxDownloadName bounds a download name, extension included.
const maxDownloadName = 150

var extOfType = map[string]string{"application/pdf": ".pdf", "image/png": ".png", "image/jpeg": ".jpg", "application/xml": ".xml", "text/xml": ".xml"}

// DownloadName is the name a document's file downloads with: "<supplier>
// <reference>.<ext>" once both are known, made safe for a file name; else
// the name it came with. The stored name stays as it is.
func DownloadName(d Document, a Attachment) string {
	base := safeName(strings.TrimSpace(d.SupplierName) + " " + strings.TrimSpace(d.Reference))
	if strings.TrimSpace(d.SupplierName) == "" || strings.TrimSpace(d.Reference) == "" || base == "" {
		return a.FileName
	}
	ext := strings.ToLower(path.Ext(a.FileName))
	if ext == "" || utf8.RuneCountInString(ext) > 5 {
		ext = extOfType[BaseType(a.ContentType)]
	}
	if r := []rune(base); len(r)+utf8.RuneCountInString(ext) > maxDownloadName {
		base = strings.TrimSpace(string(r[:maxDownloadName-utf8.RuneCountInString(ext)]))
	}
	return base + ext
}

// safeName keeps a name to what every system takes in a file name: no
// path separators, reserved characters or control characters (a slash or
// colon becomes a dash, the rest a space), one space at a time, no dots
// or spaces at either end.
func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '/' || r == '\\' || r == ':':
			b.WriteRune('-')
		case r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || unicode.IsControl(r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Trim(strings.Join(strings.Fields(b.String()), " "), ". ")
}
