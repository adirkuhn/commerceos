package smtp

import (
	"encoding/base64"
	"fmt"
	"mime"
	"strings"

	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
)

// oneLine reports a header value cannot start another header.
func oneLine(v string) bool { return !strings.ContainsAny(v, "\r\n") }

// buildMessage writes the email as sent on the wire: an HTML body, and
// with attachments a multipart/mixed message of the body and each file
// (base64, lines of 76). boundary separates the parts. from is the
// connection's address; the message may name its own sender
// (messaging.SenderHeaders).
func buildMessage(from string, msg messaging.Message, boundary string) []byte {
	var b strings.Builder
	header := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	fromHeader, replyTo := messaging.SenderHeaders(from, msg)
	header("From", fromHeader)
	if replyTo != "" {
		header("Reply-To", replyTo)
	}
	header("To", msg.To)
	header("Subject", mime.QEncoding.Encode("UTF-8", msg.Subject))
	id := msg.MessageID
	if !oneLine(id) || id == "" {
		id = messaging.NewMessageID(fromHeader)
	}
	header("Message-ID", id)
	if msg.ReceiptTo != "" && oneLine(msg.ReceiptTo) {
		header("Disposition-Notification-To", msg.ReceiptTo)
	}
	header("MIME-Version", "1.0")
	if len(msg.Attachments) == 0 {
		header("Content-Type", "text/html; charset=UTF-8")
		b.WriteString("\r\n")
		b.WriteString(msg.HTMLBody)
		return []byte(b.String())
	}
	header("Content-Type", fmt.Sprintf("multipart/mixed; boundary=%q", boundary))
	b.WriteString("\r\n")
	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s\r\n", boundary, msg.HTMLBody)
	for _, a := range msg.Attachments {
		fmt.Fprintf(&b, "--%s\r\n", boundary)
		fmt.Fprintf(&b, "Content-Type: %s\r\n", a.ContentType)
		fmt.Fprintf(&b, "Content-Disposition: %s\r\n", contentdisposition.Format("attachment", a.Filename))
		b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
		enc := base64.StdEncoding.EncodeToString(a.Data)
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return []byte(b.String())
}
