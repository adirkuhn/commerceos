// Package emailin reads a shop's mailbox for incoming documents over IMAP
// and turns its mails into domain/emailin.Message values.
package emailin

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"

	_ "github.com/emersion/go-message/charset" // Read mails in other character sets than UTF-8.
	gomail "github.com/emersion/go-message/mail"

	"github.com/adirkuhn/commerceos/domain/emailin"
)

// maxPart bounds what is read of one part of a mail; the incoming
// documents' own limit refuses larger files later.
const maxPart = 12 << 20

// documentTypes are the files taken, by content type, with the
// extensions that make a file that type when the sender left it out.
var documentTypes = map[string][]string{
	"application/pdf": {".pdf"},
	"image/png":       {".png"},
	"image/jpeg":      {".jpg", ".jpeg"},
	"application/xml": {".xml"},
}

// Parse reads a raw mail: who sent it, its subject, its text and the
// documents attached. Pictures embedded in the text (a logo in a
// signature) are not documents.
func Parse(raw []byte) (emailin.Message, error) {
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil && r == nil {
		return emailin.Message{}, fmt.Errorf("%w: %v", emailin.ErrMailUnreadable, err)
	}
	var m emailin.Message
	m.MessageID = r.Header.Get("Message-Id")
	if from, err := r.Header.AddressList("From"); err == nil && len(from) > 0 {
		m.From = from[0].String()
	}
	m.Subject, _ = r.Header.Subject()
	m.Date, _ = r.Header.Date()
	var htmlText string
	for n := 0; ; n++ {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return m, fmt.Errorf("%w: read part: %v", emailin.ErrMailUnreadable, err)
		}
		data, err := io.ReadAll(io.LimitReader(p.Body, maxPart))
		if err != nil {
			return m, fmt.Errorf("%w: read part: %v", emailin.ErrMailUnreadable, err)
		}
		switch h := p.Header.(type) {
		case *gomail.InlineHeader:
			ct, _, _ := h.ContentType()
			name := filenameOf(h.Get("Content-Disposition"), h.Get("Content-Type"))
			switch {
			case ct == "text/plain" && name == "":
				m.Text += string(data)
			case ct == "text/html" && name == "":
				htmlText += string(data)
			case documentType(ct, name) != "" && !isEmbeddedImage(ct, h.Get("Content-ID")):
				m.Files = append(m.Files, documentFile(ct, name, data, n))
			}
		case *gomail.AttachmentHeader:
			ct, _, _ := h.ContentType()
			name, _ := h.Filename()
			if documentType(ct, name) != "" {
				m.Files = append(m.Files, documentFile(ct, name, data, n))
			}
		}
	}
	if strings.TrimSpace(m.Text) == "" {
		m.Text = textOf(htmlText)
	}
	return m, nil
}

func filenameOf(disposition, contentType string) string {
	if _, params, err := mime.ParseMediaType(disposition); err == nil && params["filename"] != "" {
		return params["filename"]
	}
	if _, params, err := mime.ParseMediaType(contentType); err == nil {
		return params["name"]
	}
	return ""
}

func isEmbeddedImage(contentType, contentID string) bool {
	return strings.HasPrefix(contentType, "image/") && contentID != ""
}

// documentType is the file's content type when it is a document to take:
// as declared, else after its extension.
func documentType(contentType, name string) string {
	contentType = strings.ToLower(contentType)
	if contentType == "text/xml" {
		contentType = "application/xml"
	}
	if _, ok := documentTypes[contentType]; ok {
		return contentType
	}
	ext := strings.ToLower(path.Ext(name))
	for t, exts := range documentTypes {
		for _, e := range exts {
			if e == ext {
				return t
			}
		}
	}
	return ""
}

func documentFile(contentType, name string, data []byte, n int) emailin.File {
	t := documentType(contentType, name)
	if t == "application/pdf" && !bytes.HasPrefix(data, []byte("%PDF")) && http.DetectContentType(data) != "application/pdf" {
		t = documentType("", name)
	}
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	if name == "." || name == "/" || name == "" {
		ext := ".bin"
		if exts, ok := documentTypes[t]; ok {
			ext = exts[0]
		}
		name = fmt.Sprintf("attachment-%d%s", n+1, ext)
	}
	return emailin.File{Name: name, ContentType: t, Data: data}
}

var (
	breaks = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/tr|/li|/h[1-6])[^>]*>`)
	tags   = regexp.MustCompile(`(?s)<[^>]*>`)
	hidden = regexp.MustCompile(`(?is)<(style|script|head)[^>]*>.*?</(style|script|head)>`)
	blank  = regexp.MustCompile(`\n[ \t]*\n(\s*\n)+`)
)

// textOf is the readable text of an HTML mail.
func textOf(h string) string {
	h = hidden.ReplaceAllString(h, "")
	h = breaks.ReplaceAllString(h, "\n")
	h = tags.ReplaceAllString(h, "")
	h = html.UnescapeString(h)
	var lines []string
	for _, l := range strings.Split(h, "\n") {
		lines = append(lines, strings.Join(strings.Fields(l), " "))
	}
	return strings.TrimSpace(blank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}
