package emailin

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var pdfBytes = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")

func mail(parts ...string) []byte {
	var b strings.Builder
	b.WriteString("From: Jan Voorbeeld <jan@example.com>\r\nTo: docs@example.com\r\nSubject: Invoice 17\r\n")
	b.WriteString("Message-ID: <m-1@example.com>\r\nDate: Thu, 03 Dec 2026 10:00:00 +0100\r\nMIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: multipart/mixed; boundary=XX\r\n\r\n")
	for _, p := range parts {
		b.WriteString("--XX\r\n" + p + "\r\n")
	}
	b.WriteString("--XX--\r\n")
	return []byte(b.String())
}

func attachment(ct, name string, data []byte) string {
	return "Content-Type: " + ct + "\r\nContent-Disposition: attachment; filename=\"" + name + "\"\r\n\r\n" + string(data)
}

func TestParse_HeadersTextAndAttachments(t *testing.T) {
	raw := mail("Content-Type: text/plain; charset=utf-8\r\n\r\nSee attached.",
		attachment("application/pdf", "invoice-17.pdf", pdfBytes),
		attachment("application/octet-stream", "scan.JPG", []byte("\xff\xd8\xff\xe0jpeg")),
		attachment("application/msword", "terms.doc", []byte("doc")))

	m, err := Parse(raw)

	require.NoError(t, err)
	assert.Equal(t, "<m-1@example.com>", m.MessageID)
	assert.Contains(t, m.From, "jan@example.com")
	assert.Equal(t, "Invoice 17", m.Subject)
	assert.Equal(t, 2026, m.Date.Year())
	assert.Contains(t, m.Text, "See attached.")
	require.Len(t, m.Files, 2, "the Word file is not a document")
	assert.Equal(t, "invoice-17.pdf", m.Files[0].Name)
	assert.Equal(t, "application/pdf", m.Files[0].ContentType)
	assert.Equal(t, "image/jpeg", m.Files[1].ContentType, "typed after its extension")
}

func TestParse_HTMLOnlyMailGivesItsText(t *testing.T) {
	raw := mail("Content-Type: text/html\r\n\r\n<html><head><style>p{}</style></head><body><p>Total &euro; 12,50</p><p>Thanks</p></body></html>")

	m, err := Parse(raw)

	require.NoError(t, err)
	assert.Equal(t, "Total € 12,50\nThanks", m.Text)
	assert.Empty(t, m.Files)
}

func TestParse_SkipsEmbeddedPicturesAndCleansNames(t *testing.T) {
	raw := mail("Content-Type: image/png\r\nContent-ID: <logo>\r\nContent-Disposition: inline; filename=\"logo.png\"\r\n\r\n\x89PNG",
		attachment("application/pdf", `..\..\evil.pdf`, pdfBytes),
		attachment("application/xml", "", []byte("<Invoice/>")))

	m, err := Parse(raw)

	require.NoError(t, err)
	require.Len(t, m.Files, 2)
	assert.Equal(t, "evil.pdf", m.Files[0].Name)
	assert.Equal(t, "attachment-3.xml", m.Files[1].Name)
}

func TestParse_NotAMail(t *testing.T) {
	_, err := Parse([]byte{})
	assert.NoError(t, err, "an empty mail parses to nothing")
}

func TestBodyPDF(t *testing.T) {
	m, err := Parse(mail("Content-Type: text/plain\r\n\r\nReceipt: coffee 3,20\r\nThank you"))
	require.NoError(t, err)

	pdf, err := BodyPDF(m)

	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(pdf, []byte("%PDF")))

	empty, err := BodyPDF(m)
	require.NoError(t, err)
	assert.NotEmpty(t, empty)
}
