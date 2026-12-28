package customers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// One-time codes for a WhatsApp number (#344).
const (
	// PhoneCodeTTL is how long a code works.
	PhoneCodeTTL = 10 * time.Minute
	// PhoneCodeMaxAttempts is how many codes may be tried on one.
	PhoneCodeMaxAttempts = 5
	// PhoneCodesPerNumber and PhoneCodesPerCustomer are how many codes
	// may be sent in PhoneCodeWindow, to one number and for one customer.
	PhoneCodesPerNumber   = 3
	PhoneCodesPerCustomer = 5
	PhoneCodeWindow       = time.Hour
)

// NormalizePhoneE164 reads a typed phone number as E.164 digits without the
// plus: spaces, dashes, dots and brackets go, a leading + or 00 is the
// international prefix. A number needs its country code (8 to 15 digits,
// not starting with 0).
func NormalizePhoneE164(s string) (string, error) {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "").Replace(s)
	switch {
	case strings.HasPrefix(s, "+"):
		s = s[1:]
	case strings.HasPrefix(s, "00"):
		s = s[2:]
	}
	if len(s) < 8 || len(s) > 15 || s[0] == '0' {
		return "", ErrInvalidPhone
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return "", ErrInvalidPhone
		}
	}
	return s, nil
}

// PhoneVerification is one code sent to a number to prove it is the
// customer's. Only the code's hash is kept.
type PhoneVerification struct {
	ID          string
	TenantID    string
	CustomerID  string
	PhoneE164   string
	CodeHash    []byte
	ExpiresAt   time.Time
	Attempts    int
	ConfirmedAt *time.Time
	CreatedAt   time.Time
}

// NewPhoneVerification makes a code for phone, sent at now; it returns
// the code to send.
func NewPhoneVerification(customerID, phone string, now time.Time) (PhoneVerification, string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return PhoneVerification{}, "", fmt.Errorf("newPhoneVerification: %w", err)
	}
	code := fmt.Sprintf("%06d", n.Int64())
	return PhoneVerification{CustomerID: customerID, PhoneE164: phone, CodeHash: hashPhoneCode(code),
		ExpiresAt: now.Add(PhoneCodeTTL), CreatedAt: now}, code, nil
}

func hashPhoneCode(code string) []byte {
	h := sha256.Sum256([]byte(strings.TrimSpace(code)))
	return h[:]
}

// Confirm tries code at now. A wrong code uses up a try; once the tries
// are used up, or the code expired or was used, no code works.
func (v *PhoneVerification) Confirm(code string, now time.Time) error {
	switch {
	case v.ConfirmedAt != nil:
		return ErrPhoneCodeUsed
	case v.Attempts >= PhoneCodeMaxAttempts:
		return ErrPhoneCodeTooManyAttempts
	case !now.Before(v.ExpiresAt):
		return ErrPhoneCodeExpired
	}
	v.Attempts++
	if subtle.ConstantTimeCompare(hashPhoneCode(code), v.CodeHash) != 1 {
		return ErrPhoneCodeWrong
	}
	at := now
	v.ConfirmedAt = &at
	return nil
}

// PhoneCodeAllowed says another code may be sent, given how many went to
// the number and for the customer in the last PhoneCodeWindow.
func PhoneCodeAllowed(toNumber, forCustomer int) error {
	if toNumber >= PhoneCodesPerNumber || forCustomer >= PhoneCodesPerCustomer {
		return ErrPhoneCodeRateLimited
	}
	return nil
}

// ConfirmPhone makes phone the customer's confirmed WhatsApp number.
func (c *Customer) ConfirmPhone(phone string, now time.Time) {
	at := now
	c.PhoneE164, c.PhoneConfirmedAt = phone, &at
}

// StopWhatsApp is the customer asking for no more WhatsApp messages: the
// number is no longer confirmed (never used until confirmed again) and
// shipment updates go by email. The number stays, so messages they write
// are still theirs.
func (c *Customer) StopWhatsApp() {
	c.PhoneConfirmedAt = nil
	if c.TrackingChannel == TrackingWhatsApp || c.TrackingChannel == TrackingBoth {
		c.TrackingChannel = TrackingEmail
	}
}

// PhoneCodeText is the WhatsApp message that carries code, in language
// (en, nl or pt-BR; English for any other).
func PhoneCodeText(code, language string) string {
	switch {
	case strings.HasPrefix(language, "pt"):
		return fmt.Sprintf("Seu código de confirmação é %s. Ele vale por 10 minutos. Se não foi você que pediu, ignore esta mensagem.", code)
	case strings.HasPrefix(language, "nl"):
		return fmt.Sprintf("Je bevestigingscode is %s. Hij is 10 minuten geldig. Heb je hier niet om gevraagd, negeer dit bericht dan.", code)
	}
	return fmt.Sprintf("Your code is %s. It is valid for 10 minutes. If you did not ask for it, ignore this message.", code)
}

// PhoneVerificationRepository keeps the codes sent.
type PhoneVerificationRepository interface {
	Create(ctx context.Context, v *PhoneVerification) error
	FindByID(ctx context.Context, id string) (*PhoneVerification, error)
	// Save writes Attempts and ConfirmedAt.
	Save(ctx context.Context, v *PhoneVerification) error
	// CountSince is how many codes went to phone, and for customerID,
	// since since.
	CountSince(ctx context.Context, phone, customerID string, since time.Time) (toNumber, forCustomer int, err error)
}
