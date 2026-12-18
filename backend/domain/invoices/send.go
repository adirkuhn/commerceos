package invoices

import (
	"context"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/sendstate"
)

// SendMethod is how an invoice reaches its customer.
type SendMethod string

const (
	// SendEmail emails it with its PDF (and its UBL file when asked).
	SendEmail SendMethod = "email"
	// SendManual records that the shop sent it itself.
	SendManual SendMethod = "manual"
)

const (
	// MaxSendRecipients bounds the addresses one email goes to.
	MaxSendRecipients = 10
	// MaxSendMessage bounds an email's message.
	MaxSendMessage = 10000
	maxSendSubject = 200
	// maxSendAhead is how far ahead an email can be planned.
	maxSendAhead = 365 * 24 * time.Hour
)

var (
	ErrSendMethod            = errs.New("INVOICE_SEND_METHOD", "an invoice is sent by email or marked as sent")
	ErrSendNoRecipient       = errs.New("INVOICE_SEND_NO_RECIPIENT", "add an email address to send the invoice to")
	ErrSendInvalidRecipient  = errs.New("INVOICE_SEND_INVALID_RECIPIENT", "each email address must be a plain, valid address, given once")
	ErrSendTooManyRecipients = errs.New("INVOICE_SEND_TOO_MANY_RECIPIENTS", "an invoice can be emailed to at most 10 addresses at once")
	ErrSendSubject           = errs.New("INVOICE_SEND_SUBJECT", "an email needs a subject of one line, at most 200 characters")
	ErrSendMessageTooLong    = errs.New("INVOICE_SEND_MESSAGE_TOO_LONG", "the message can be at most 10000 characters")
	ErrSendTime              = errs.New("INVOICE_SEND_TIME", "an email can be planned from now up to a year ahead; an invoice marked as sent is not planned")
	ErrSendNotWaiting        = errs.New("INVOICE_SEND_NOT_WAITING", "only an email still waiting for its time can be cancelled")
	ErrSendNotFound          = errs.New("INVOICE_SEND_NOT_FOUND", "send not found")
	ErrSendKey               = errs.New("INVOICE_SEND_KEY", "the idempotency key must be at most 100 printable characters without spaces")
	ErrSendKeyReused         = errs.New("INVOICE_SEND_KEY_REUSED", "this idempotency key was already used to send something else")
)

// SendRequest is how the shop asks to send an invoice. Subject and Body
// may name a workflow's placeholders; they are filled in when the email
// goes out.
type SendRequest struct {
	Method     SendMethod
	Recipients []string
	Subject    string
	Body       string
	AttachUBL  bool
	// ScheduledFor nil sends at once.
	ScheduledFor *time.Time
	// IdempotencyKey makes one user action send once: a repeat with the
	// same key gets the first send back. Optional.
	IdempotencyKey string
}

// Send is an invoice going (or gone) to its customer. An email send
// keeps whom it went to and its text (Recipients, Subject, Body; filled
// in once it went) as the one record of that email; a cancelled one
// forgets them. The PDF it carried is the invoice's own, not copied.
type Send struct {
	ID           string
	TenantID     string
	InvoiceID    string
	Method       SendMethod
	AttachUBL    bool
	Recipients   []string
	Subject      string
	Body         string
	ScheduledFor *time.Time
	// ClaimedAt is when its email started going out; SentAt or FailedAt
	// ends it.
	ClaimedAt *time.Time
	SentAt    *time.Time
	FailedAt  *time.Time
	// Error is why its email failed (FailReason); "" unless it did.
	Error          string
	CancelledAt    *time.Time
	IdempotencyKey string
	CreatedBy      string
	CreatedAt      time.Time
}

// SendDue is a planned email whose time has come, of any shop.
type SendDue struct {
	TenantID  string
	InvoiceID string
	SendID    string
}

// SendRepository keeps an invoice's sends, scoped to the tenant in ctx by
// RLS.
type SendRepository interface {
	// List is the invoice's sends, oldest first.
	List(ctx context.Context, invoiceID string) ([]Send, error)
	// Get is one of the invoice's sends; ErrSendNotFound when there is none.
	Get(ctx context.Context, invoiceID, id string) (*Send, error)
	// Create stores a send; ID is assigned. When the shop already has a
	// send with s's IdempotencyKey, nothing is stored and that send is
	// returned instead.
	Create(ctx context.Context, s *Send) (existing *Send, err error)
	// Claim takes a planned email whose time has come at now for
	// sending; nil when it is no longer waiting (taken, sent, cancelled).
	Claim(ctx context.Context, invoiceID, id string, now time.Time) (*Send, error)
	// Update stores how a send ended (sent, failed or cancelled), only
	// from a state it can end from; ErrSendNotWaiting otherwise.
	Update(ctx context.Context, s *Send) error
	// RetextWaiting gives the invoice's planned emails still waiting (not
	// yet claimed) whose subject and body are exactly from the text to.
	RetextWaiting(ctx context.Context, invoiceID string, from, to EmailText) error
	// Due lists, across every shop (ctx bypasses RLS), the planned emails
	// waiting whose time is at or before now.
	Due(ctx context.Context, now time.Time) ([]SendDue, error)
}

// EmailText is an email's subject and body, as a planned send keeps them
// (values in braces, trimmed).
type EmailText struct {
	Subject, Body string
}

// NewSend checks a request to send invoice invoiceID. Sent at once (or
// marked as sent) it is sent now and keeps no email; planned, it waits
// with its email until its time.
func NewSend(invoiceID string, in SendRequest, by string, now time.Time) (*Send, error) {
	key, ok := sendstate.CleanKey(in.IdempotencyKey)
	if !ok {
		return nil, ErrSendKey
	}
	s := &Send{InvoiceID: invoiceID, Method: in.Method, IdempotencyKey: key, CreatedBy: by, CreatedAt: now}
	switch in.Method {
	case SendManual:
		if in.ScheduledFor != nil {
			return nil, ErrSendTime
		}
	case SendEmail:
		to, err := cleanRecipients(in.Recipients)
		if err != nil {
			return nil, err
		}
		subject := strings.TrimSpace(in.Subject)
		if subject == "" || strings.ContainsAny(subject, "\r\n") || utf8.RuneCountInString(subject) > maxSendSubject {
			return nil, ErrSendSubject
		}
		if utf8.RuneCountInString(in.Body) > MaxSendMessage {
			return nil, ErrSendMessageTooLong
		}
		s.AttachUBL = in.AttachUBL
		if in.ScheduledFor != nil {
			at := in.ScheduledFor.UTC()
			if at.Before(now) || at.Sub(now) > maxSendAhead {
				return nil, ErrSendTime
			}
			s.ScheduledFor, s.Recipients, s.Subject, s.Body = &at, to, subject, strings.TrimSpace(in.Body)
			return s, nil
		}
		// Going now: taken before the email goes, sent once it went.
		s.ClaimedAt, s.Recipients, s.Subject, s.Body = &now, to, subject, strings.TrimSpace(in.Body)
		return s, nil
	default:
		return nil, ErrSendMethod
	}
	s.SentAt = &now
	return s, nil
}

// SameAs reports whether a send stored under the same idempotency key is
// this one asked again: the same invoice, the same way.
func (s Send) SameAs(stored Send) bool {
	return s.InvoiceID == stored.InvoiceID && s.Method == stored.Method
}

func (s Send) times() sendstate.Times {
	return sendstate.Times{Scheduled: s.ScheduledFor, Claimed: s.ClaimedAt, Sent: s.SentAt, Failed: s.FailedAt, Cancelled: s.CancelledAt}
}

// State is where the send stands at now.
func (s Send) State(now time.Time) sendstate.State { return sendstate.Of(s.times(), now) }

// Sending reports an email taken for sending that has not ended.
func (s Send) Sending() bool { return s.times().Sending() }

// Claim takes a waiting email whose time has come at now for sending.
func (s *Send) Claim(now time.Time) error {
	if !s.DueAt(now) {
		return ErrSendNotWaiting
	}
	s.ClaimedAt = &now
	return nil
}

func cleanRecipients(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, r := range in {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		addr, err := mail.ParseAddress(r)
		if err != nil || addr.Address != r || seen[strings.ToLower(r)] {
			return nil, ErrSendInvalidRecipient
		}
		seen[strings.ToLower(r)] = true
		out = append(out, r)
	}
	switch {
	case len(out) == 0:
		return nil, ErrSendNoRecipient
	case len(out) > MaxSendRecipients:
		return nil, ErrSendTooManyRecipients
	}
	return out, nil
}

// Waiting reports a planned email nobody has taken, sent or cancelled.
func (s Send) Waiting() bool { return s.times().Waiting() }

// DueAt reports a waiting email whose time has come at now.
func (s Send) DueAt(now time.Time) bool {
	return s.Waiting() && !s.ScheduledFor.After(now)
}

// AsSent keeps the subject and message as they went out, their
// placeholders filled in: the send is the one record of its email.
func (s *Send) AsSent(subject, body string) { s.Subject, s.Body = subject, body }

// MarkSent records that the email went out at now; its email is kept.
func (s *Send) MarkSent(now time.Time) { s.SentAt = &now }

// MarkFailed records that the email could not go out, and why; it is
// kept and not tried again by itself.
func (s *Send) MarkFailed(now time.Time, why error) {
	s.FailedAt, s.Error = &now, FailReason(why)
}

// MaxFailReason is the most characters of a failed email's reason kept.
const MaxFailReason = 500

// credentialsInURL is the user and password part of an address
// (scheme://user:password@host).
var credentialsInURL = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s@]+@`)

// FailReason is err as kept with a failed email, for the shop to read:
// the mail server's (or the app's) words on one line, without any
// user:password in an address, and at most MaxFailReason characters.
// The mail client never puts its password in an error; this makes sure.
func FailReason(err error) string {
	if err == nil {
		return ""
	}
	text := credentialsInURL.ReplaceAllString(strings.Join(strings.Fields(err.Error()), " "), "${1}***@")
	if r := []rune(text); len(r) > MaxFailReason {
		text = string(r[:MaxFailReason-1]) + "…"
	}
	return text
}

// Cancel stops a waiting email from going out.
func (s *Send) Cancel(now time.Time) error {
	if !s.Waiting() {
		return ErrSendNotWaiting
	}
	s.CancelledAt = &now
	s.forget()
	return nil
}

// forget drops a cancelled email's text: it never went.
func (s *Send) forget() { s.Recipients, s.Subject, s.Body = nil, "", "" }

// CanSend reports whether the invoice can be sent from here: issued, and
// one of the shop's own.
func (i Invoice) CanSend() error {
	if i.External {
		return ErrExternalNotHere
	}
	if i.Status != Issued {
		return ErrNotIssued
	}
	return nil
}

// LastSent is when the invoice last went to its customer; nil when it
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
