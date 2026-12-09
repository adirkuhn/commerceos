package quotes

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"image"
	"image/png"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Answer is how a customer answered a quote online.
type Answer string

const (
	Accepted Answer = "accepted"
	Rejected Answer = "rejected"
)

// Status is where a quote stands. It is read from the quote, its sends
// and its online answer; it is never stored.
type Status string

const (
	StatusDraft    Status = "draft"
	StatusFinal    Status = "final"
	StatusSent     Status = "sent"
	StatusAccepted Status = "accepted"
	StatusRejected Status = "rejected"
	StatusExpired  Status = "expired"
)

// Statuses are all the statuses, in the order a quote goes through them.
var Statuses = []Status{StatusDraft, StatusFinal, StatusSent, StatusAccepted, StatusRejected, StatusExpired}

const (
	// MaxSignatureBytes bounds a drawn signature's PNG.
	MaxSignatureBytes = 300 << 10
	maxSignatureSide  = 3000
	maxSignerName     = 120
	maxRejectReason   = 2000
	maxUserAgent      = 400
	tokenBytes        = 32
)

var (
	ErrQuoteAnswered  = errs.New("QUOTE_ANSWERED", "the customer already answered this quote; it can no longer change")
	ErrSigningOff     = errs.New("QUOTE_SIGNING_OFF", "online answering is switched off in the quote's workflow")
	ErrLinkNotFound   = errs.New("QUOTE_LINK_NOT_FOUND", "this link is not valid (any more)")
	ErrSignerName     = errs.New("QUOTE_SIGNER_NAME", "give a name of at most 120 characters")
	ErrSignerEmail    = errs.New("QUOTE_SIGNER_EMAIL", "give a valid email address")
	ErrSignature      = errs.New("QUOTE_SIGNATURE", "draw a signature")
	ErrRejectReason   = errs.New("QUOTE_REJECT_REASON", "the reason can be at most 2000 characters")
	ErrShopSignsFirst = errs.New("QUOTE_SHOP_SIGNS_FIRST", "the quote's workflow lets the shop sign before sending; this one does not")
)

// Signature is someone's drawn signature: a PNG, with who drew it, from
// where and when.
type Signature struct {
	Name  string
	Email string
	// Image is the PNG drawn.
	Image     []byte
	IP        string
	UserAgent string
	SignedAt  time.Time
	// SignedBy is the user who signed for the shop; "" for a customer.
	SignedBy string
}

// Online is a quote's online answering: the link the customer opens (kept
// as a hash), the shop's signature, and the customer's answer.
type Online struct {
	QuoteID  string
	TenantID string
	// TokenHash is the SHA-256 of the link's token; nil before any link.
	TokenHash     []byte
	LinkExpiresAt *time.Time
	// Shop is the shop's signature, when it signed.
	Shop       *Signature
	Answer     Answer
	AnsweredAt *time.Time
	// Customer is who accepted, with their signature; nil unless accepted.
	Customer *Signature
	// RejectReason is why the customer declined, if they said.
	RejectReason string
}

// Answered reports the customer answered.
func (o Online) Answered() bool { return o.Answer != "" }

// NewLink makes a new link valid for days from now, replacing any earlier
// one; it returns the token, which is never stored.
func (o *Online) NewLink(now time.Time, days int) (string, error) {
	if o.Answered() {
		return "", ErrQuoteAnswered
	}
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	exp := now.UTC().Add(time.Duration(days) * 24 * time.Hour)
	o.TokenHash, o.LinkExpiresAt = HashToken(token), &exp
	return token, nil
}

// HashToken is how a link's token is kept.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Opens reports whether token opens this quote's page at now: its own,
// not expired.
func (o Online) Opens(token string, now time.Time) bool {
	if o.TokenHash == nil || o.LinkExpiresAt == nil || !now.Before(*o.LinkExpiresAt) {
		return false
	}
	return subtle.ConstantTimeCompare(o.TokenHash, HashToken(token)) == 1
}

// SignAsShop puts the shop's signature on the quote, before the customer
// answers.
func (o *Online) SignAsShop(sig Signature) error {
	if o.Answered() {
		return ErrQuoteAnswered
	}
	if err := sig.check(false); err != nil {
		return err
	}
	o.Shop = &sig
	return nil
}

// Accept is the customer accepting with their signature.
func (o *Online) Accept(sig Signature) error {
	if o.Answered() {
		return ErrQuoteAnswered
	}
	if err := sig.check(true); err != nil {
		return err
	}
	at := sig.SignedAt
	o.Answer, o.AnsweredAt, o.Customer = Accepted, &at, &sig
	return nil
}

// Reject is the customer declining, with an optional reason.
func (o *Online) Reject(reason string, now time.Time) error {
	if o.Answered() {
		return ErrQuoteAnswered
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxRejectReason {
		return ErrRejectReason
	}
	at := now.UTC()
	o.Answer, o.AnsweredAt, o.RejectReason = Rejected, &at, reason
	return nil
}

// Signatures are the signatures shown on the signed quote: the shop's
// (only once the customer accepted) and the customer's.
func (o Online) Signatures() []Signature {
	if o.Answer != Accepted || o.Customer == nil {
		return nil
	}
	var out []Signature
	if o.Shop != nil {
		out = append(out, *o.Shop)
	}
	return append(out, *o.Customer)
}

func (s *Signature) check(needEmail bool) error {
	s.Name, s.Email = strings.TrimSpace(s.Name), strings.TrimSpace(s.Email)
	if s.Name == "" || utf8.RuneCountInString(s.Name) > maxSignerName {
		return ErrSignerName
	}
	if needEmail || s.Email != "" {
		addr, err := mail.ParseAddress(s.Email)
		if err != nil || addr.Address != s.Email {
			return ErrSignerEmail
		}
	}
	if err := CheckSignatureImage(s.Image); err != nil {
		return err
	}
	if utf8.RuneCountInString(s.UserAgent) > maxUserAgent {
		s.UserAgent = string([]rune(s.UserAgent)[:maxUserAgent])
	}
	s.SignedAt = s.SignedAt.UTC()
	return nil
}

// CheckSignatureImage checks a drawn signature: a PNG of reasonable size
// with something drawn on it.
func CheckSignatureImage(data []byte) error {
	if len(data) == 0 || len(data) > MaxSignatureBytes {
		return ErrSignature
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return ErrSignature
	}
	b := img.Bounds()
	if b.Dx() < 20 || b.Dy() < 10 || b.Dx() > maxSignatureSide || b.Dy() > maxSignatureSide || blank(img) {
		return ErrSignature
	}
	return nil
}

// blank reports an image with nothing drawn: every pixel the same.
func blank(img image.Image) bool {
	b := img.Bounds()
	first := img.At(b.Min.X, b.Min.Y)
	r0, g0, b0, a0 := first.RGBA()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bb, a := img.At(x, y).RGBA()
			if r != r0 || g != g0 || bb != b0 || a != a0 {
				return false
			}
		}
	}
	return true
}

// DecodeSignatureDataURL reads a canvas's "data:image/png;base64,..." URL.
func DecodeSignatureDataURL(url string) ([]byte, error) {
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(url, prefix) || len(url) > len(prefix)+MaxSignatureBytes*4/3+4 {
		return nil, ErrSignature
	}
	data, err := base64.StdEncoding.DecodeString(url[len(prefix):])
	if err != nil {
		return nil, ErrSignature
	}
	return data, CheckSignatureImage(data)
}

// StatusOf is where the quote stands on day today: draft; accepted or
// rejected once answered; expired when its offer or its unanswered link
// ran out; sent; else final.
func StatusOf(number int64, sentAt *time.Time, validUntil *time.Time, answer Answer, linkExpiresAt *time.Time, now time.Time) Status {
	today := dateOf(now)
	switch {
	case number == 0:
		return StatusDraft
	case answer == Accepted:
		return StatusAccepted
	case answer == Rejected:
		return StatusRejected
	case validUntil != nil && today.After(*validUntil):
		return StatusExpired
	case linkExpiresAt != nil && !now.Before(*linkExpiresAt):
		return StatusExpired
	case sentAt != nil:
		return StatusSent
	}
	return StatusFinal
}

// Status is where the quote stands at now.
func (q Quote) Status(now time.Time) Status {
	return StatusOf(q.Number, q.SentAt, q.ValidUntil, q.Answer, q.LinkExpiresAt, now)
}

// Status is where the listed quote stands at now.
func (s Summary) Status(now time.Time) Status {
	return StatusOf(s.Number, s.SentAt, s.ValidUntil, s.Answer, s.LinkExpiresAt, now)
}

// ValidStatus reports a known status.
func ValidStatus(s string) bool {
	for _, v := range Statuses {
		if string(v) == s {
			return true
		}
	}
	return false
}

// OnlineRepository keeps quotes' online answering, scoped to the tenant
// in ctx by RLS.
type OnlineRepository interface {
	// Online is the quote's; an empty one (QuoteID set) when it has none.
	Online(ctx context.Context, quoteID string) (*Online, error)
	// SaveOnline stores it, replacing what was kept.
	SaveOnline(ctx context.Context, o *Online) error
	// ByTokenHash finds, across every shop (ctx bypasses RLS), the
	// answering whose link has this hash; ErrLinkNotFound when none.
	ByTokenHash(ctx context.Context, hash []byte) (*Online, error)
}
