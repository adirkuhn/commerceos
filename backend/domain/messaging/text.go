package messaging

import (
	"html"
	"strings"
)

// TextHTML is a plain-text message as email HTML: each paragraph (split
// on blank lines) a <p>, single line breaks kept as <br>, text escaped.
func TextHTML(text string) string {
	var body strings.Builder
	for _, para := range strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n\n") {
		if para = strings.TrimSpace(para); para != "" {
			body.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(para), "\n", "<br>") + "</p>")
		}
	}
	return body.String()
}
