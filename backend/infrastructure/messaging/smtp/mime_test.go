package smtp

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/messaging"
)

func TestBuildMessage_plainHTML(t *testing.T) {
	raw := buildMessage("shop@example.com", messaging.Message{To: "jan@example.com", Subject: "Factuur 2026-0001", HTMLBody: "<p>Hallo</p>"}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	assert.Equal(t, "shop@example.com", m.Header.Get("From"))
	assert.Equal(t, "jan@example.com", m.Header.Get("To"))
	assert.Equal(t, "Factuur 2026-0001", m.Header.Get("Subject"))
	assert.Equal(t, "text/html; charset=UTF-8", m.Header.Get("Content-Type"))
	body, _ := io.ReadAll(m.Body)
	assert.Equal(t, "<p>Hallo</p>", string(body))
}

func TestBuildMessage_subjectOutsideASCIIIsEncoded(t *testing.T) {
	raw := buildMessage("shop@example.com", messaging.Message{To: "jan@example.com", Subject: "Orçamento Q-0001"}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	assert.NotContains(t, m.Header["Subject"][0], "ç", "encoded on the wire")
	decoded, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	require.NoError(t, err)
	assert.Equal(t, "Orçamento Q-0001", decoded)
}

func TestBuildMessage_withAttachment(t *testing.T) {
	pdf := []byte("%PDF-1.3 example")
	raw := buildMessage("shop@example.com", messaging.Message{To: "jan@example.com", Subject: "Invoice", HTMLBody: "<p>See attached</p>",
		Attachments: []messaging.Attachment{{Filename: "invoice-2026-0001.pdf", ContentType: "application/pdf", Data: pdf}}}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	mediaType, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	require.NoError(t, err)
	assert.Equal(t, "multipart/mixed", mediaType)
	r := multipart.NewReader(m.Body, params["boundary"])

	html, err := r.NextPart()
	require.NoError(t, err)
	assert.Equal(t, "text/html; charset=UTF-8", html.Header.Get("Content-Type"))
	b, _ := io.ReadAll(html)
	assert.Equal(t, "<p>See attached</p>", string(b))

	att, err := r.NextPart()
	require.NoError(t, err)
	assert.Equal(t, "application/pdf", att.Header.Get("Content-Type"))
	assert.Equal(t, "invoice-2026-0001.pdf", att.FileName())
	assert.Equal(t, "base64", att.Header.Get("Content-Transfer-Encoding"))
	enc, _ := io.ReadAll(att)
	got, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(enc), "\r\n", ""))
	require.NoError(t, err)
	assert.Equal(t, pdf, got)

	_, err = r.NextPart()
	assert.ErrorIs(t, err, io.EOF)
}

func TestBuildMessage_attachmentNameWithAccents(t *testing.T) {
	raw := buildMessage("shop@example.com", messaging.Message{To: "jan@example.com", Subject: "Fatura", HTMLBody: "<p>x</p>",
		Attachments: []messaging.Attachment{
			{Filename: "Café Zé - 2026-0001.pdf", ContentType: "application/pdf", Data: []byte("%PDF")},
			{Filename: "Café Zé - 2026-0001.xml", ContentType: "application/xml", Data: []byte("<Invoice/>")},
		}}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	require.NoError(t, err)
	r := multipart.NewReader(m.Body, params["boundary"])
	_, err = r.NextPart()
	require.NoError(t, err)
	for _, want := range []string{"Café Zé - 2026-0001.pdf", "Café Zé - 2026-0001.xml"} {
		att, err := r.NextPart()
		require.NoError(t, err)
		assert.Equal(t, want, att.FileName(), "UTF-8 name (RFC 2231)")
		assert.Contains(t, att.Header.Get("Content-Disposition"), `filename="Cafe Ze - 2026-0001.`, "ASCII stand-in")
	}
}

func TestBuildMessage_senderIdentity(t *testing.T) {
	raw := buildMessage("shop@example.com", messaging.Message{To: "jan@example.com", Subject: "Invoice",
		FromName: "Example Outlet", FromAddress: "outlet@example.org"}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	from, err := mail.ParseAddress(m.Header.Get("From"))
	require.NoError(t, err)
	assert.Equal(t, "Example Outlet", from.Name)
	assert.Equal(t, "shop@example.com", from.Address, "another domain is not sent from")
	assert.Equal(t, "outlet@example.org", m.Header.Get("Reply-To"))
}

func TestBuildMessage_noReplyToWithoutSender(t *testing.T) {
	raw := buildMessage("shop@example.com", messaging.Message{To: "jan@example.com", Subject: "Invoice"}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	assert.Empty(t, m.Header.Get("Reply-To"))
}

func TestBuildMessage_carriesItsMessageIDAndAsksForAReadReceipt(t *testing.T) {
	raw := buildMessage("shop@example.com", messaging.Message{To: "jan@example.com", Subject: "Invoice", MessageID: "<abc123@example.com>",
		ReceiptTo: "receipts@example.com"}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	assert.Equal(t, "<abc123@example.com>", m.Header.Get("Message-ID"))
	assert.Equal(t, "receipts@example.com", m.Header.Get("Disposition-Notification-To"))
}

func TestBuildMessage_withoutOneGetsANewMessageIDAndAsksNoReceipt(t *testing.T) {
	raw := buildMessage("Shop <shop@example.com>", messaging.Message{To: "jan@example.com", Subject: "Hi"}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	assert.Regexp(t, `^<[0-9a-f]{32}@example\.com>$`, m.Header.Get("Message-ID"))
	_, asked := m.Header["Disposition-Notification-To"]
	assert.False(t, asked)
}

func TestBuildMessage_headerValuesCannotAddHeaders(t *testing.T) {
	raw := buildMessage("shop@example.com", messaging.Message{To: "jan@example.com", Subject: "Hi",
		MessageID: "<a@example.com>\r\nBcc: x@example.com", ReceiptTo: "r@example.com\r\nBcc: y@example.com"}, "b1")

	m, err := mail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	assert.Empty(t, m.Header.Get("Bcc"))
	assert.Regexp(t, `^<[0-9a-f]{32}@example\.com>$`, m.Header.Get("Message-ID"), "a broken one is replaced")
	_, asked := m.Header["Disposition-Notification-To"]
	assert.False(t, asked)
}
