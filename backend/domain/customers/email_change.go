package customers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/mail"
	"strings"
	"time"
)

// EmailChangeStatus is where a request to change a customer's email
// address stands (#344).
type EmailChangeStatus string

const (
	// EmailChangePending: waiting for the customer to open the link sent
	// to the new address.
	EmailChangePending EmailChangeStatus = "pending"
	// EmailChangeConfirmed: the new address is theirs; waiting for staff.
	EmailChangeConfirmed EmailChangeStatus = "confirmed"
	// EmailChangeApproved: the customer's email is the new address.
	EmailChangeApproved EmailChangeStatus = "approved"
	// EmailChangeRefused: staff said no; the old address stays.
	EmailChangeRefused EmailChangeStatus = "refused"
	// EmailChangeCancelled: a newer request replaced it.
	EmailChangeCancelled EmailChangeStatus = "cancelled"

	// EmailChangeTTL is how long the confirmation link works.
	EmailChangeTTL = 48 * time.Hour
)

// EmailChange is a request to change a customer's email address: the new
// address is confirmed by a link sent to it, then staff approve or refuse
// it. Until approved, the old address stays in use. Only the link's
// token hash is kept.
type EmailChange struct {
	ID          string
	TenantID    string
	CustomerID  string
	OldEmail    string
	NewEmail    string
	TokenHash   []byte
	Status      EmailChangeStatus
	ExpiresAt   time.Time
	RequestedBy string
	ConfirmedAt *time.Time
	DecidedAt   *time.Time
	DecidedBy   string
	// Reason is why staff refused it, if they said.
	Reason    string
	CreatedAt time.Time
}

// NormalizeEmail is address trimmed and lower-cased; ErrInvalidEmail for
// anything but a plain address.
func NormalizeEmail(address string) (string, error) {
	e := strings.ToLower(strings.TrimSpace(address))
	parsed, err := mail.ParseAddress(e)
	if err != nil || parsed.Address != e {
		return "", ErrInvalidEmail
	}
	return e, nil
}

// EmailRemovable refuses emptying an email a customer had: carriers need
// one to tell them about their parcel.
func EmailRemovable(before, after string) error {
	if strings.TrimSpace(before) != "" && strings.TrimSpace(after) == "" {
		return ErrEmailRequired
	}
	return nil
}

// HashEmailChangeToken is how a link's token is kept and found.
func HashEmailChangeToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// NewEmailChange asks for c's email to become address, at now; it returns
// the token of the confirmation link (256 bits, URL-safe).
func NewEmailChange(c Customer, address, requestedBy string, now time.Time) (EmailChange, string, error) {
	email, err := NormalizeEmail(address)
	if err != nil {
		return EmailChange{}, "", err
	}
	if strings.EqualFold(email, strings.TrimSpace(c.Email)) {
		return EmailChange{}, "", ErrEmailUnchanged
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return EmailChange{}, "", fmt.Errorf("newEmailChange: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	return EmailChange{CustomerID: c.ID, OldEmail: c.Email, NewEmail: email, TokenHash: HashEmailChangeToken(token),
		Status: EmailChangePending, ExpiresAt: now.Add(EmailChangeTTL), RequestedBy: requestedBy, CreatedAt: now}, token, nil
}

// Open says the request still waits for the customer or for staff.
func (e *EmailChange) Open() bool {
	return e.Status == EmailChangePending || e.Status == EmailChangeConfirmed
}

// Confirm is the customer opening the link at now.
func (e *EmailChange) Confirm(now time.Time) error {
	if e.Status != EmailChangePending {
		return ErrEmailChangeNotPending
	}
	if !now.Before(e.ExpiresAt) {
		return ErrEmailChangeExpired
	}
	at := now
	e.Status, e.ConfirmedAt = EmailChangeConfirmed, &at
	return nil
}

// Approve is staff accepting the confirmed address.
func (e *EmailChange) Approve(by string, now time.Time) error {
	if e.Status != EmailChangeConfirmed {
		return ErrEmailChangeNotConfirmed
	}
	e.decide(EmailChangeApproved, by, now)
	return nil
}

// Refuse is staff saying no, with an optional reason.
func (e *EmailChange) Refuse(by, reason string, now time.Time) error {
	if !e.Open() {
		return ErrEmailChangeClosed
	}
	e.decide(EmailChangeRefused, by, now)
	e.Reason = strings.TrimSpace(reason)
	return nil
}

// Cancel closes an open request a newer one replaces.
func (e *EmailChange) Cancel(now time.Time) {
	if e.Open() {
		e.decide(EmailChangeCancelled, "", now)
	}
}

func (e *EmailChange) decide(s EmailChangeStatus, by string, now time.Time) {
	at := now
	e.Status, e.DecidedBy, e.DecidedAt = s, by, &at
}

// EmailChangeRepository keeps the requests.
type EmailChangeRepository interface {
	Create(ctx context.Context, e *EmailChange) error
	FindByID(ctx context.Context, id string) (*EmailChange, error)
	// FindByTokenHash is the request whose link token hashes to hash.
	FindByTokenHash(ctx context.Context, hash []byte) (*EmailChange, error)
	// ListByCustomer is the customer's requests, newest first.
	ListByCustomer(ctx context.Context, customerID string) ([]EmailChange, error)
	// ListOpen is every request waiting for staff or the customer, newest first.
	ListOpen(ctx context.Context) ([]EmailChange, error)
	// Save writes the status and its times.
	Save(ctx context.Context, e *EmailChange) error
}

// EmailChangeMail is the message with the confirmation link sent to the new
// address, in language.
func EmailChangeMail(link, language string) (subject, body string) {
	switch {
	case strings.HasPrefix(language, "pt"):
		return "Confirme seu novo e-mail", fmt.Sprintf("Olá,\n\nFoi pedido que este endereço passe a ser o seu e-mail conosco. Para confirmar, abra o link abaixo (vale 48 horas):\n\n%s\n\nDepois, a loja aprova a troca. Se não foi você que pediu, ignore este e-mail: nada muda.\n", link)
	case strings.HasPrefix(language, "nl"):
		return "Bevestig je nieuwe e-mailadres", fmt.Sprintf("Hallo,\n\nEr is gevraagd om dit adres je e-mailadres bij ons te maken. Open de link hieronder om het te bevestigen (48 uur geldig):\n\n%s\n\nDaarna keurt de winkel de wijziging goed. Heb je hier niet om gevraagd, negeer deze e-mail dan: er verandert niets.\n", link)
	}
	return "Confirm your new email address", fmt.Sprintf("Hello,\n\nIt was asked to make this address your email with us. To confirm, open the link below (valid for 48 hours):\n\n%s\n\nThe shop then approves the change. If you did not ask for this, ignore this email: nothing changes.\n", link)
}

// EmailChangedNotice tells the old address its email with the shop is now
// newEmail, in language.
func EmailChangedNotice(newEmail, language string) (subject, body string) {
	switch {
	case strings.HasPrefix(language, "pt"):
		return "Seu e-mail foi alterado", fmt.Sprintf("Olá,\n\nSeu e-mail conosco agora é %s. As próximas mensagens vão para lá.\n\nSe não foi você que pediu, responda a este e-mail ou fale com a loja.\n", newEmail)
	case strings.HasPrefix(language, "nl"):
		return "Je e-mailadres is gewijzigd", fmt.Sprintf("Hallo,\n\nJe e-mailadres bij ons is nu %s. Volgende berichten gaan daarheen.\n\nHeb je hier niet om gevraagd, antwoord dan op deze e-mail of neem contact op met de winkel.\n", newEmail)
	}
	return "Your email address was changed", fmt.Sprintf("Hello,\n\nYour email with us is now %s. Next messages go there.\n\nIf you did not ask for this, reply to this email or contact the shop.\n", newEmail)
}
