package invoices

import (
	"context"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/errs"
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
}

// Send is an invoice going (or gone) to its customer. Its email
// (Recipients, Subject, Body) is kept only while it waits for its time;
// what was sent is the invoice's own, so nothing else is copied.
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
	SentAt       *time.Time
	CancelledAt  *time.Time
	CreatedBy    string
	CreatedAt    time.Time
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
	// Create stores a send; ID is assigned.
	Create(ctx context.Context, s *Send) error
	// Update stores a send's state (sent or cancelled).
	Update(ctx context.Context, s *Send) error
	// Due lists, across every shop (ctx bypasses RLS), the planned emails
	// waiting whose time is at or before now.
	Due(ctx context.Context, now time.Time) ([]SendDue, error)
}

// NewSend checks a request to send invoice invoiceID. Sent at once (or
// marked as sent) it is sent now and keeps no email; planned, it waits
// with its email until its time.
func NewSend(invoiceID string, in SendRequest, by string, now time.Time) (*Send, error) {
	s := &Send{InvoiceID: invoiceID, Method: in.Method, CreatedBy: by, CreatedAt: now}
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
	default:
		return nil, ErrSendMethod
	}
	s.SentAt = &now
	return s, nil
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
		return ErrSendNotWaiting
	}
	s.CancelledAt = &now
	s.forget()
	return nil
}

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
