package incoming

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// ErrEmailAlreadyAdded refuses a mail whose documents were added before.
var ErrEmailAlreadyAdded = errs.New("INCOMING_EMAIL_ALREADY_ADDED", "this mail's documents were already added")

// ErrNotMailed refuses to ignore the sender of a document that did not
// come in by mail.
var ErrNotMailed = errs.New("INCOMING_NOT_MAILED", "this document did not come in by mail")

const (
	maxEmailSender  = 320
	maxEmailSubject = 500
)

// Email is a mail that brought documents in (domain/emailin). Key tells
// it apart from every other mail of the shop (a hash, see emailin.Key);
// From and Subject are shown on its documents.
type Email struct {
	ID         string
	TenantID   string
	Key        string
	From       string
	Subject    string
	ReceivedAt *time.Time
	CreatedAt  time.Time
}

// NewEmail keeps a mail's sender and subject, one line each and cut to
// their limits.
func NewEmail(tenantID, key, from, subject string, receivedAt time.Time, now time.Time) Email {
	e := Email{TenantID: tenantID, Key: key, From: oneLine(from, maxEmailSender), Subject: oneLine(subject, maxEmailSubject), CreatedAt: now}
	if !receivedAt.IsZero() {
		r := receivedAt.UTC()
		e.ReceivedAt = &r
	}
	return e
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

// EmailRepository keeps the mails documents came with.
type EmailRepository interface {
	// CreateEmail stores the mail; ErrEmailAlreadyAdded when its key is
	// known.
	CreateEmail(ctx context.Context, e *Email) error
}
