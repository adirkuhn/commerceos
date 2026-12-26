package messaging

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/mail"
	"regexp"
	"strings"
)

// FallbackMessageIDDomain is the right side of a Message-ID when the
// sender's address is not known.
const FallbackMessageIDDomain = "commerceos.invalid"

var domainShape = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// NewMessageID is a new, unique Message-ID (RFC 5322) on the domain of
// from, the address the email goes out from ("Name <a@b>" or "a@b"):
// "<random@domain>". Without a usable address it is on
// FallbackMessageIDDomain.
func NewMessageID(from string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+).
	return "<" + hex.EncodeToString(b) + "@" + messageIDDomain(from) + ">"
}

func messageIDDomain(from string) string {
	a, err := mail.ParseAddress(strings.TrimSpace(from))
	if err != nil {
		return FallbackMessageIDDomain
	}
	d := strings.ToLower(domainOf(a.Address))
	if !domainShape.MatchString(d) {
		return FallbackMessageIDDomain
	}
	return d
}

// FromAddress is the bare address an email goes out from through a
// connection sending as connFrom (see SenderHeaders); "" when not known.
func FromAddress(connFrom string, msg Message) string {
	from, _ := SenderHeaders(connFrom, msg)
	a, err := mail.ParseAddress(from)
	if err != nil {
		return ""
	}
	return a.Address
}

// WithMessageID gives msg a new Message-ID on the domain it goes out
// from through a connection sending as connFrom, unless it has one.
func WithMessageID(connFrom string, msg Message) Message {
	if msg.MessageID == "" {
		msg.MessageID = NewMessageID(FromAddress(connFrom, msg))
	}
	return msg
}

// NormalMessageID is a Message-ID as kept and compared: "<id>", without
// spaces around it or a comment after it; "" when there is none.
func NormalMessageID(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '>'); strings.HasPrefix(s, "<") && i > 0 {
		s = s[1:i]
	} else if f := strings.Fields(s); len(f) > 0 {
		s = strings.Trim(f[0], "<>")
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return "<" + s + ">"
}

// SenderAddresser is a Client that knows the address it sends as.
type SenderAddresser interface {
	SenderAddress(ctx context.Context) (string, error)
}

// SenderAddressOf is the address client sends as; "" when it cannot say.
func SenderAddressOf(ctx context.Context, client Client) (string, error) {
	if a, ok := client.(SenderAddresser); ok {
		return a.SenderAddress(ctx)
	}
	return "", nil
}
