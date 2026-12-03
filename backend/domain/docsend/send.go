// Package docsend is a sales document (a quote or an order confirmation)
// going to its customer: emailed now, emailed at a time picked, or marked
// as sent when the shop sent it itself. What was sent is the document's
// own, so a send keeps only how and when -- and, while a planned email
// waits, to whom and with what words.
package docsend

import (
	"context"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Method is how a document reaches its customer.
type Method string

const (
	// Email emails it with its PDF attached.
	Email Method = "email"
	// Manual records that the shop sent it itself.
	Manual Method = "manual"
)

const (
	// MaxRecipients bounds the addresses one email goes to.
	MaxRecipients = 10
	// MaxMessage bounds an email's message.
	MaxMessage = 10000
	maxSubject = 200
	// maxAhead is how far ahead an email can be planned.
	maxAhead = 365 * 24 * time.Hour
)

var (
	ErrMethod            = errs.New("DOCUMENT_SEND_METHOD", "a document is sent by email or marked as sent")
	ErrNoRecipient       = errs.New("DOCUMENT_SEND_NO_RECIPIENT", "add an email address to send it to")
	ErrInvalidRecipient  = errs.New("DOCUMENT_SEND_INVALID_RECIPIENT", "each email address must be a plain, valid address, given once")
	ErrTooManyRecipients = errs.New("DOCUMENT_SEND_TOO_MANY_RECIPIENTS", "a document can be emailed to at most 10 addresses at once")
	ErrSubject           = errs.New("DOCUMENT_SEND_SUBJECT", "an email needs a subject of one line, at most 200 characters")
	ErrMessageTooLong    = errs.New("DOCUMENT_SEND_MESSAGE_TOO_LONG", "the message can be at most 10000 characters")
	ErrTime              = errs.New("DOCUMENT_SEND_TIME", "an email can be planned from now up to a year ahead; a document marked as sent is not planned")
	ErrNotWaiting        = errs.New("DOCUMENT_SEND_NOT_WAITING", "only an email still waiting for its time can be cancelled")
	ErrNotFound          = errs.New("DOCUMENT_SEND_NOT_FOUND", "send not found")
	ErrOnlineByEmail     = errs.New("DOCUMENT_SEND_ONLINE_BY_EMAIL", "a link to answer online goes out by email only")
)

// Request is how the shop asks to send a document.
type Request struct {
	Method     Method
	Recipients []string
	Subject    string
	Body       string
	// ScheduledFor nil sends at once.
	ScheduledFor *time.Time
	// Online adds a link where the customer answers the document (a
	// quote) online; by email only.
	Online bool
}

// Send is a document going (or gone) to its customer.
type Send struct {
	ID           string
	TenantID     string
	DocumentID   string
	Method       Method
	Recipients   []string
	Subject      string
	Body         string
	ScheduledFor *time.Time
	SentAt       *time.Time
	CancelledAt  *time.Time
	CreatedBy    string
	CreatedAt    time.Time
	// Online: the email carries a link to answer the document online.
	Online bool
}

// Due is a planned email whose time has come, of any shop.
type Due struct {
	TenantID   string
	DocumentID string
	SendID     string
}

// Repository keeps one kind of document's sends, scoped to the tenant in
// ctx by RLS.
type Repository interface {
	// List is the document's sends, oldest first.
	List(ctx context.Context, documentID string) ([]Send, error)
	// Get is one of the document's sends; ErrNotFound when there is none.
	Get(ctx context.Context, documentID, id string) (*Send, error)
	// Create stores a send; ID is assigned.
	Create(ctx context.Context, s *Send) error
	// Update stores a send's state (sent or cancelled).
	Update(ctx context.Context, s *Send) error
	// Due lists, across every shop (ctx bypasses RLS), the planned emails
	// waiting whose time is at or before now.
	Due(ctx context.Context, now time.Time) ([]Due, error)
}

// New checks a request to send document documentID. Sent at once (or
// marked as sent) it is sent now and keeps no email; planned, it waits
// with its email until its time.
func New(documentID string, in Request, by string, now time.Time) (*Send, error) {
	s := &Send{DocumentID: documentID, Method: in.Method, CreatedBy: by, CreatedAt: now, Online: in.Online}
	switch in.Method {
	case Manual:
		if in.ScheduledFor != nil {
			return nil, ErrTime
		}
		if in.Online {
			return nil, ErrOnlineByEmail
		}
	case Email:
		to, err := CleanRecipients(in.Recipients)
		if err != nil {
			return nil, err
		}
		subject := strings.TrimSpace(in.Subject)
		if subject == "" || strings.ContainsAny(subject, "\r\n") || utf8.RuneCountInString(subject) > maxSubject {
			return nil, ErrSubject
		}
		if utf8.RuneCountInString(in.Body) > MaxMessage {
			return nil, ErrMessageTooLong
		}
		if in.ScheduledFor != nil {
			at := in.ScheduledFor.UTC()
			if at.Before(now) || at.Sub(now) > maxAhead {
				return nil, ErrTime
			}
			s.ScheduledFor, s.Recipients, s.Subject, s.Body = &at, to, subject, strings.TrimSpace(in.Body)
			return s, nil
		}
	default:
		return nil, ErrMethod
	}
	s.SentAt = &now
	return s, nil
}

// CleanRecipients is the addresses given, trimmed and without blanks:
// each a plain valid address, given once, 1 to MaxRecipients of them.
func CleanRecipients(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, r := range in {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		addr, err := mail.ParseAddress(r)
		if err != nil || addr.Address != r || seen[strings.ToLower(r)] {
			return nil, ErrInvalidRecipient
		}
		seen[strings.ToLower(r)] = true
		out = append(out, r)
	}
	switch {
	case len(out) == 0:
		return nil, ErrNoRecipient
	case len(out) > MaxRecipients:
		return nil, ErrTooManyRecipients
	}
	return out, nil
}

// Waiting reports a planned email not sent or cancelled yet.
func (s Send) Waiting() bool {
	return s.ScheduledFor != nil && s.SentAt == nil && s.CancelledAt == nil
}

// DueAt reports a waiting email whose time has come at now.
func (s Send) DueAt(now time.Time) bool {
	return s.Waiting() && !s.ScheduledFor.After(now)
}

// MarkSent records that the email went out at now; its email is no
// longer kept.
func (s *Send) MarkSent(now time.Time) {
	s.SentAt = &now
	s.forget()
}

// Cancel stops a waiting email from going out.
func (s *Send) Cancel(now time.Time) error {
	if !s.Waiting() {
		return ErrNotWaiting
	}
	s.CancelledAt = &now
	s.forget()
	return nil
}

func (s *Send) forget() { s.Recipients, s.Subject, s.Body = nil, "", "" }

// LastSent is when the document last went to its customer; nil when it
// never did.
func LastSent(sends []Send) *time.Time {
	var last *time.Time
	for _, s := range sends {
		if s.SentAt != nil && (last == nil || s.SentAt.After(*last)) {
			last = s.SentAt
		}
	}
	return last
}
