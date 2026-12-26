package emailin

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"net/textproto"
	"strings"

	"github.com/adirkuhn/commerceos/domain/emailin"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

const (
	// maxReceiptParts bounds the parts looked through for the
	// notification; maxNotification what is read of it.
	maxReceiptParts = 20
	maxNotification = 64 << 10
	reportType      = "disposition-notification"
)

// ParseReceipt reads a raw mail as a read receipt (a message disposition
// notification, RFC 8098: multipart/report with report-type
// disposition-notification, its message/disposition-notification part
// saying which email it is about and what happened to it). ok false: the
// mail is no receipt (another mail, a delivery report). ok true with an
// error: a receipt that cannot be read (emailin.ErrMailUnreadable).
// Standard library only.
func ParseReceipt(raw []byte) (r mcDomain.ReadReceipt, ok bool, err error) {
	m, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return r, false, nil
	}
	mediaType, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/report" || !strings.EqualFold(strings.TrimSpace(params["report-type"]), reportType) {
		return r, false, nil
	}
	if d, err := m.Header.Date(); err == nil {
		r.Date = d.UTC()
	}
	fields, err := notification(m.Body, params["boundary"])
	if err != nil {
		return r, true, fmt.Errorf("%w: read receipt: %v", emailin.ErrMailUnreadable, err)
	}
	r.OriginalMessageID = strings.TrimSpace(fields.Get("Original-Message-ID"))
	r.Disposition = dispositionType(fields.Get("Disposition"))
	r.FinalRecipient = recipientAddress(fields.Get("Final-Recipient"))
	r.OriginalRecipient = recipientAddress(fields.Get("Original-Recipient"))
	if r.Disposition == "" || r.FinalRecipient == "" {
		return r, true, fmt.Errorf("%w: read receipt without disposition or final recipient", emailin.ErrMailUnreadable)
	}
	return r, true, nil
}

// notification is the fields of the report's
// message/disposition-notification part.
func notification(body io.Reader, boundary string) (textproto.MIMEHeader, error) {
	if boundary == "" {
		return nil, errors.New("no boundary")
	}
	mr := multipart.NewReader(body, boundary)
	for i := 0; i < maxReceiptParts; i++ {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		ct, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		if ct != "message/disposition-notification" {
			continue
		}
		var data io.Reader = io.LimitReader(p, maxNotification)
		if strings.EqualFold(strings.TrimSpace(p.Header.Get("Content-Transfer-Encoding")), "base64") {
			data = base64.NewDecoder(base64.StdEncoding, data) // line breaks are skipped
		}
		return readFields(data)
	}
	return nil, errors.New("no disposition notification part")
}

// readFields reads header-like fields, in one or more groups separated
// by blank lines (the per-message and per-recipient fields).
func readFields(r io.Reader) (textproto.MIMEHeader, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	out := textproto.MIMEHeader{}
	tr := textproto.NewReader(bufio.NewReader(bytes.NewReader(append(bytes.TrimLeft(b, "\r\n"), "\r\n\r\n"...))))
	for {
		h, err := tr.ReadMIMEHeader()
		for k, v := range h {
			out[k] = append(out[k], v...)
		}
		if err != nil || len(h) == 0 {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("empty disposition notification")
	}
	return out, nil
}

// dispositionType is the disposition type of a Disposition field
// ("manual-action/MDN-sent-manually; displayed"), lower case and without
// an old-style modifier ("displayed/error").
func dispositionType(v string) string {
	_, t, ok := strings.Cut(v, ";")
	if !ok {
		return ""
	}
	t, _, _ = strings.Cut(t, "/")
	t, _, _ = strings.Cut(t, "(")
	return strings.ToLower(strings.TrimSpace(t))
}

// recipientAddress is the address of a Final-Recipient or
// Original-Recipient field ("rfc822; anna@example.com"); "" when it has
// no plain address.
func recipientAddress(v string) string {
	kind, addr, ok := strings.Cut(v, ";")
	if !ok || !strings.EqualFold(strings.TrimSpace(kind), "rfc822") {
		return ""
	}
	a, err := netmail.ParseAddress(strings.TrimSpace(addr))
	if err != nil {
		return ""
	}
	return a.Address
}
