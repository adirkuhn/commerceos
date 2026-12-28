package messagecenter

import (
	"context"
	"errors"
	"html"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/sendstate"
)

// SentEmailSource is what sent an email.
type SentEmailSource string

const (
	SentEmailSourceAutomation   SentEmailSource = "automation"
	SentEmailSourceNotification SentEmailSource = "notification"
	SentEmailSourceSignInLink   SentEmailSource = "sign_in_link"
	SentEmailSourceNewsletter   SentEmailSource = "newsletter"
	// SentEmailSourceSupplierIssues: a purchase order's missing/damaged
	// items emailed to the supplier (procurement).
	SentEmailSourceSupplierIssues SentEmailSource = "supplier_issues"
	// SentEmailSourceInvoice: an invoice or credit note emailed to its
	// customer, by hand or by an order rule. These are read from the
	// invoice's own sends, not kept in the history: they go with the
	// invoice and are not deleted from here.
	SentEmailSourceInvoice SentEmailSource = "invoice"
	// SentEmailSourceQuote and SentEmailSourceOrder: a quote or an order
	// confirmation emailed to its customer, read from the document's own
	// sends like invoice emails.
	SentEmailSourceQuote SentEmailSource = "quote"
	SentEmailSourceOrder SentEmailSource = "order"
	// SentEmailSourcePaymentReminder: an overdue invoice's reminder.
	SentEmailSourcePaymentReminder SentEmailSource = "payment_reminder"
	// SentEmailSourceSignedQuote: a quote accepted online, emailed signed
	// to whoever accepted it and to the shop.
	SentEmailSourceSignedQuote SentEmailSource = "signed_quote"
	// SentEmailSourceOrderUpdate: a WhatsApp message about an order's
	// status or delivery.
	SentEmailSourceOrderUpdate SentEmailSource = "order_update"
	// SentEmailSourceWhatsAppBot: the WhatsApp assistant's reply to a
	// customer.
	SentEmailSourceWhatsAppBot SentEmailSource = "whatsapp_bot"
)

func (s SentEmailSource) Valid() bool {
	switch s {
	case SentEmailSourceAutomation, SentEmailSourceNotification, SentEmailSourceSignInLink, SentEmailSourceNewsletter, SentEmailSourceSupplierIssues,
		SentEmailSourceInvoice, SentEmailSourceQuote, SentEmailSourceOrder, SentEmailSourcePaymentReminder, SentEmailSourceSignedQuote,
		SentEmailSourceOrderUpdate, SentEmailSourceWhatsAppBot:
		return true
	}
	return false
}

// Document reports a source read from a document's own sends (invoice,
// quote, order): never kept, purged or erased here.
func (s SentEmailSource) Document() bool {
	return s == SentEmailSourceInvoice || s == SentEmailSourceQuote || s == SentEmailSourceOrder
}

// SentEmailStatus is what happened to a message. Sent means the mail
// server (or the WhatsApp connection) accepted it; delivery to the inbox
// isn't reported back over SMTP.
type SentEmailStatus string

const (
	SentEmailSent    SentEmailStatus = "sent"
	SentEmailFailed  SentEmailStatus = "failed"
	SentEmailSkipped SentEmailStatus = "skipped"
	// Sending is saved and going out now; Unknown was saved as sending
	// sendstate.StuckAfter ago and never ended -- it may or may not have
	// gone and is never sent again by itself (read, not stored). Scheduled
	// is a document email planned for later.
	SentEmailScheduled SentEmailStatus = "scheduled"
	SentEmailSending   SentEmailStatus = "sending"
	SentEmailUnknown   SentEmailStatus = "unknown"
)

func (s SentEmailStatus) Valid() bool {
	switch s {
	case SentEmailSent, SentEmailFailed, SentEmailSkipped, SentEmailScheduled, SentEmailSending, SentEmailUnknown:
		return true
	}
	return false
}

// Why an automation email was skipped (SentEmail.Reason for SentEmailSkipped).
const (
	SkipNoRecipient      = "no_recipient"
	SkipTemplateDisabled = "template_disabled"
	// SkipToldAlready: another message told the customer already (a
	// refund in the packing changes message is not "under review" too).
	SkipToldAlready = "told_already"
	// SkipChoseWhatsApp: the customer wants tracking messages on WhatsApp
	// only, and it went there (#344).
	SkipChoseWhatsApp = "chose_whatsapp"
)

// SentEmail is one message of the shop's sent-message history (email or
// WhatsApp). It is saved before it is sent. Entries are kept until the
// shop deletes them or its keep days pass; a document email (invoice,
// quote, order) is the document's own and goes only with it.
type SentEmail struct {
	ID        string
	TenantID  string
	Source    SentEmailSource
	Channel   messaging.Channel
	Recipient string // empty for a skip with nobody to send to
	Subject   string
	HTMLBody  string
	Status    SentEmailStatus
	// Reason is the mail server's error for SentEmailFailed, a Skip* code
	// for SentEmailSkipped, empty for SentEmailSent.
	Reason string
	// RuleID, TemplateID and TriggerSubject are set for automation emails.
	RuleID         string
	TemplateID     string
	TriggerSubject string
	// InvoiceID, InvoiceNumber and CreditNote are set for invoice emails.
	InvoiceID     string
	InvoiceNumber string
	CreditNote    bool
	// QuoteID and QuoteNumber are set for quote emails.
	QuoteID     string
	QuoteNumber string
	// SalesOrderID is the order the message is about, CustomerID the
	// customer it went to; empty when none. OrderNumber and CustomerName
	// are read with them.
	SalesOrderID string
	OrderNumber  string
	CustomerID   string
	CustomerName string
	// SentBy is the user who sent it; empty for a rule or the system.
	SentBy string
	// Language is the language the message was written in (#297 part 4);
	// "" for one sent before languages were kept.
	Language locale.Locale
	// MessageID is the email's Message-ID header, when it has one.
	MessageID string
	// Reads are its recipients whose mail app said it was displayed (read
	// receipts), first read first; a document email to several addresses
	// can have one per address.
	Reads []SentEmailRead
	// DedupeKey makes a message sent for an event saved once: a
	// redelivered event finds it instead of sending it again.
	DedupeKey string
	// CreatedAt is when the message was saved (just before it went), or
	// for a document email when it went, failed, started or is planned.
	CreatedAt time.Time
}

// MaxDedupeKey bounds a dedupe key.
const MaxDedupeKey = 200

// StateAt is a saved message's state at now: one still sending after
// sendstate.StuckAfter is unknown.
func (e SentEmail) StateAt(now time.Time) SentEmailStatus {
	if e.Status == SentEmailSending && now.Sub(e.CreatedAt) > sendstate.StuckAfter {
		return SentEmailUnknown
	}
	return e.Status
}

// TextBody is a plain-text message (WhatsApp, a text email) as the
// history shows it: escaped and kept as written.
func TextBody(text string) string {
	return `<pre style="white-space:pre-wrap;font-family:inherit">` + html.EscapeString(text) + `</pre>`
}

// SentEmailFilter narrows the history list; zero values don't filter.
type SentEmailFilter struct {
	Status  SentEmailStatus
	Source  SentEmailSource
	Channel messaging.Channel
	// SalesOrderID: messages about the order (also its order
	// confirmations and invoice emails); CustomerID: messages to the
	// customer (also their documents' emails).
	SalesOrderID string
	CustomerID   string
	// Query matches recipient or subject, case-insensitively.
	Query   string
	From    *time.Time
	To      *time.Time
	Page    int
	PerPage int
}

const (
	defaultSentEmailsPerPage = 50
	maxSentEmailsPerPage     = 200
)

// Normalized fills in paging defaults and caps the page size.
func (f SentEmailFilter) Normalized() SentEmailFilter {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = defaultSentEmailsPerPage
	}
	if f.PerPage > maxSentEmailsPerPage {
		f.PerPage = maxSentEmailsPerPage
	}
	return f
}

type SentEmailRepository interface {
	// Create saves e; ID is assigned. When the shop already has a message
	// with e's DedupeKey: one that failed (it did not go) is taken again
	// as e -- its words, state and time renewed, ID set; any other (sent,
	// sending, unknown, skipped) is left alone and nothing is saved:
	// ErrSentEmailDuplicate.
	Create(ctx context.Context, e *SentEmail) error
	// Finish ends a message saved as sending: sent, or failed with
	// reason; ErrSentEmailNotSending when it is not sending.
	Finish(ctx context.Context, id string, status SentEmailStatus, reason string, at time.Time) error
	// List returns one page, newest first, without HTMLBody, and the total
	// number of entries matching the filter: the history and the shop's
	// invoice emails (not cancelled ones) together.
	List(ctx context.Context, f SentEmailFilter) ([]SentEmail, int, error)
	// FindByID finds an entry of either; an invoice email's HTMLBody is
	// its message as HTML.
	FindByID(ctx context.Context, id string) (*SentEmail, error)
	// Delete removes the given history entries and returns the ids it
	// removed; invoice emails are never removed.
	Delete(ctx context.Context, ids []string) ([]string, error)
	// Export is every message to customerID with its body, documents'
	// emails included, oldest first.
	Export(ctx context.Context, customerID string) ([]SentEmail, error)
	// DeleteForCustomer removes the saved messages to customerID (never
	// document emails) and returns how many.
	DeleteForCustomer(ctx context.Context, customerID string) (int, error)
	// DeleteBefore removes the saved messages created before cutoff and
	// returns how many.
	DeleteBefore(ctx context.Context, cutoff time.Time) (int, error)
}

// SentEmailSettings is how long a shop keeps its saved messages.
type SentEmailSettings struct {
	TenantID string
	// KeepDays nil keeps them forever (the default).
	KeepDays *int
}

// MaxKeepDays bounds KeepDays (about a hundred years).
const MaxKeepDays = 36500

// Validate checks KeepDays is 1..MaxKeepDays when set.
func (s SentEmailSettings) Validate() error {
	if s.KeepDays != nil && (*s.KeepDays < 1 || *s.KeepDays > MaxKeepDays) {
		return ErrSentEmailKeepDays
	}
	return nil
}

// Cutoff is before when saved messages go at now; ok false keeps all.
func (s SentEmailSettings) Cutoff(now time.Time) (time.Time, bool) {
	if s.KeepDays == nil {
		return time.Time{}, false
	}
	return now.AddDate(0, 0, -*s.KeepDays), true
}

type SentEmailSettingsRepository interface {
	// Get is the tenant's settings in ctx; a shop without any keeps
	// forever.
	Get(ctx context.Context) (SentEmailSettings, error)
	Save(ctx context.Context, s SentEmailSettings) error
	// WithKeepDays lists, across every shop (ctx bypasses RLS), the
	// settings of shops that keep their messages a limited time.
	WithKeepDays(ctx context.Context) ([]SentEmailSettings, error)
}

var (
	ErrSentEmailNotFound = errs.New("SENT_EMAIL_NOT_FOUND", "sent email not found")
	ErrSentEmailFilter   = errs.New("SENT_EMAIL_INVALID_FILTER", "unknown sent email status or source")
	ErrNoSentEmailsGiven = errs.New("SENT_EMAIL_IDS_REQUIRED", "choose at least one sent email to delete")
	ErrSentEmailKeepDays = errs.New("SENT_EMAIL_KEEP_DAYS", "messages are kept forever or for 1 to 36500 days")
	ErrSentEmailCustomer = errs.New("SENT_EMAIL_CUSTOMER_REQUIRED", "choose the customer whose messages to export or erase")

	// ErrSentEmailDuplicate: a message with this dedupe key was saved
	// before and did not fail -- it is not sent again.
	ErrSentEmailDuplicate = errors.New("sent message already saved")
	// ErrSentEmailNotSending: the message is not sending (any more).
	ErrSentEmailNotSending = errors.New("sent message is not sending")
)
