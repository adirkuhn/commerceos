package customers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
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

// How a number is confirmed.
const (
	// MethodCode: a code sent by WhatsApp to the number, typed back.
	MethodCode = "code"
	// MethodLink: the customer sends the shop a token from their own
	// WhatsApp (a wa.me link); the number is the one it comes from.
	MethodLink = "link"
	// PhoneLinkTTL is how long a link works.
	PhoneLinkTTL = 24 * time.Hour
	// PhoneLinksPerCustomer is how many links may be made for one customer
	// in PhoneCodeWindow (#374: a shop's server asks for one per tap).
	PhoneLinksPerCustomer = 5
)

// PhoneLinkAllowed says another link may be made for a customer, given how
// many were made for them in the last PhoneCodeWindow.
func PhoneLinkAllowed(forCustomer int) error {
	if forCustomer >= PhoneLinksPerCustomer {
		return ErrPhoneLinkRateLimited
	}
	return nil
}

// ParseLinkTrackingChannel reads the tracking channel a link sets once the
// number is confirmed: none, whatsapp or both (email alone needs no
// number).
func ParseLinkTrackingChannel(s string) (TrackingChannel, error) {
	switch ch := TrackingChannel(s); ch {
	case "", TrackingWhatsApp, TrackingBoth:
		return ch, nil
	}
	return "", ErrInvalidTrackingChannel
}

// PhoneVerification is one try to prove a number is the customer's: a
// code sent to it, or a link they send from it. Only the code's or
// token's hash is kept.
type PhoneVerification struct {
	ID         string
	TenantID   string
	CustomerID string
	Method     string
	// PhoneE164 is the number: given for a code, the sender's once a link
	// was used.
	PhoneE164   string
	CodeHash    []byte
	ExpiresAt   time.Time
	Attempts    int
	ConfirmedAt *time.Time
	CreatedAt   time.Time
	// TrackingChannel is a link's: the channel the customer's shipment
	// updates switch to once the number is confirmed (#374). Empty: the
	// choice is left as it is.
	TrackingChannel TrackingChannel
	// SalesOrderID is a link's: the order it was asked for with, whose
	// language the replies about the number go in (#386); nil none.
	SalesOrderID *string
}

// NewPhoneVerification makes a code for phone, sent at now; it returns
// the code to send.
func NewPhoneVerification(customerID, phone string, now time.Time) (PhoneVerification, string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return PhoneVerification{}, "", fmt.Errorf("newPhoneVerification: %w", err)
	}
	code := fmt.Sprintf("%06d", n.Int64())
	return PhoneVerification{CustomerID: customerID, Method: MethodCode, PhoneE164: phone, CodeHash: hashPhoneCode(code),
		ExpiresAt: now.Add(PhoneCodeTTL), CreatedAt: now}, code, nil
}

func hashPhoneCode(code string) []byte {
	h := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return h[:]
}

// HashPhoneLinkToken is how a link's token is kept and found.
func HashPhoneLinkToken(token string) []byte { return hashPhoneCode(token) }

// linkAlphabet leaves out 0/O and 1/I, which read alike.
const linkAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewPhoneLink makes a link for customerID at now; it returns the token
// the customer sends (8 characters, about 40 bits).
func NewPhoneLink(customerID string, now time.Time) (PhoneVerification, string, error) {
	b := make([]byte, 8)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(linkAlphabet))))
		if err != nil {
			return PhoneVerification{}, "", fmt.Errorf("newPhoneLink: %w", err)
		}
		b[i] = linkAlphabet[n.Int64()]
	}
	token := string(b)
	return PhoneVerification{CustomerID: customerID, Method: MethodLink, CodeHash: hashPhoneCode(token),
		ExpiresAt: now.Add(PhoneLinkTTL), CreatedAt: now}, token, nil
}

// PhoneLinkText is the message the customer sends: "CONFIRM-<token>".
func PhoneLinkText(token string) string { return "CONFIRM-" + token }

var phoneLinkPattern = regexp.MustCompile(`(?i)\bCONFIRM-([A-Z0-9]{8})\b`)

// ParsePhoneLinkText finds a link's token in a message, whatever else the
// customer wrote around it.
func ParsePhoneLinkText(text string) (string, bool) {
	m := phoneLinkPattern.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return strings.ToUpper(m[1]), true
}

// PhoneLinkURL opens WhatsApp on the customer's phone with the message to
// the shop's number written out.
func PhoneLinkURL(shopPhone, token string) string {
	return "https://wa.me/" + shopPhone + "?text=" + url.PathEscape(PhoneLinkText(token))
}

// ConfirmFrom uses a link at now: the message came from phone.
func (v *PhoneVerification) ConfirmFrom(phone string, now time.Time) error {
	switch {
	case v.Method != MethodLink:
		return ErrPhoneVerificationNotFound
	case v.ConfirmedAt != nil:
		return ErrPhoneCodeUsed
	case !now.Before(v.ExpiresAt):
		return ErrPhoneCodeExpired
	}
	at := now
	v.PhoneE164, v.ConfirmedAt = phone, &at
	return nil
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

// PhoneLinkReply is what the shop answers a customer who sent a link's
// token: their number is confirmed, the link is no longer valid, or the
// number is another customer's (staff must merge them).
type PhoneLinkReply int

const (
	PhoneLinkConfirmed PhoneLinkReply = iota
	PhoneLinkInvalid
	PhoneLinkNumberInUse
)

// Text is the reply in language.
func (r PhoneLinkReply) Text(language string) string {
	texts := map[PhoneLinkReply][3]string{ // en, pt, nl
		PhoneLinkConfirmed: {"Thank you! This number is confirmed: shipment updates can come here now. Reply STOP to stop them.",
			"Obrigado! Este número está confirmado: as atualizações do envio podem chegar aqui agora. Responda STOP para pará-las.",
			"Dank je! Dit nummer is bevestigd: updates over je zending kunnen nu hier komen. Antwoord STOP om ze te stoppen."},
		PhoneLinkInvalid: {"This confirmation link is no longer valid. Ask the shop for a new one.",
			"Este link de confirmação não vale mais. Peça um novo à loja.",
			"Deze bevestigingslink is niet meer geldig. Vraag de winkel om een nieuwe."},
		PhoneLinkNumberInUse: {"This number is already linked to another account. The shop will contact you.",
			"Este número já está ligado a outra conta. A loja vai entrar em contato.",
			"Dit nummer is al aan een ander account gekoppeld. De winkel neemt contact met je op."},
	}[r]
	switch {
	case strings.HasPrefix(language, "pt"):
		return texts[1]
	case strings.HasPrefix(language, "nl"):
		return texts[2]
	}
	return texts[0]
}

// IsStopText says a customer's message asks for no more WhatsApp
// messages: STOP (or PARAR, STOPPEN), alone.
func IsStopText(text string) bool {
	switch strings.ToUpper(strings.Trim(strings.TrimSpace(text), ".!")) {
	case "STOP", "PARAR", "STOPPEN":
		return true
	}
	return false
}

// WhatsAppStoppedText answers a customer who sent STOP, in language.
func WhatsAppStoppedText(language string) string {
	switch {
	case strings.HasPrefix(language, "pt"):
		return "Pronto: você não vai mais receber mensagens nossas pelo WhatsApp. As atualizações do envio vão por e-mail."
	case strings.HasPrefix(language, "nl"):
		return "Gelukt: je krijgt geen WhatsApp-berichten meer van ons. Updates over je zending komen per e-mail."
	}
	return "Done: you will get no more WhatsApp messages from us. Shipment updates go by email."
}

// PhoneVerificationRepository keeps the codes sent.
type PhoneVerificationRepository interface {
	Create(ctx context.Context, v *PhoneVerification) error
	FindByID(ctx context.Context, id string) (*PhoneVerification, error)
	// FindLink is the link whose token hashes to tokenHash.
	FindLink(ctx context.Context, tokenHash []byte) (*PhoneVerification, error)
	// Save writes Attempts and ConfirmedAt.
	Save(ctx context.Context, v *PhoneVerification) error
	// CountSince is how many codes (not links) went to phone, and for customerID,
	// since since.
	CountSince(ctx context.Context, phone, customerID string, since time.Time) (toNumber, forCustomer int, err error)
	// CountLinksSince is how many links were made for customerID since since.
	CountLinksSince(ctx context.Context, customerID string, since time.Time) (int, error)
}

// PhoneLinkMail is the email with a WhatsApp confirmation link, sent when
// a customer asks for one from the shop's site (#344), in language.
func PhoneLinkMail(link, language string) (subject, body string) {
	switch {
	case strings.HasPrefix(language, "pt"):
		return "Confirme seu WhatsApp", fmt.Sprintf("Olá,\n\nPara receber as atualizações do envio pelo WhatsApp, abra este link no celular e envie a mensagem que aparecer (vale 24 horas):\n\n%s\n\nSe não foi você que pediu, ignore este e-mail.\n", link)
	case strings.HasPrefix(language, "nl"):
		return "Bevestig je WhatsApp", fmt.Sprintf("Hallo,\n\nWil je updates over je zending via WhatsApp? Open deze link op je telefoon en verstuur het bericht dat verschijnt (24 uur geldig):\n\n%s\n\nHeb je hier niet om gevraagd, negeer deze e-mail dan.\n", link)
	}
	return "Confirm your WhatsApp", fmt.Sprintf("Hello,\n\nTo get shipment updates on WhatsApp, open this link on your phone and send the message that appears (valid for 24 hours):\n\n%s\n\nIf you did not ask for this, ignore this email.\n", link)
}
