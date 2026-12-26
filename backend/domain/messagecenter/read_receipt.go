package messagecenter

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/settings"
)

// AsksReadReceipt is the one place that decides which emails ask the
// customer's mail app for a read receipt (Disposition-Notification-To,
// RFC 8098): an order confirmation, a quote, an invoice or credit note,
// and an automation email to the customer. toCustomer says the email
// goes to the customer the message is about (not to staff or a rule's
// extra recipient). Sign-in links, newsletters, staff notifications,
// supplier emails and every other kind never ask. The shop can switch
// it off (ReadReceiptSettings).
func (s SentEmailSource) AsksReadReceipt(toCustomer bool) bool {
	switch s {
	case SentEmailSourceInvoice, SentEmailSourceQuote, SentEmailSourceOrder:
		return true
	case SentEmailSourceAutomation:
		return toCustomer
	}
	return false
}

// ReadReceiptSettings is whether a shop asks for read receipts and where
// they go.
type ReadReceiptSettings struct {
	TenantID string
	// Ask false asks for none; a shop asks by default.
	Ask bool
	// Address receives the receipts; "" is the address each email goes
	// out from (the shop's sender). CommerceOS only sees a receipt that
	// arrives in the mailbox email-in reads.
	Address string
}

// MaxReadReceiptAddress bounds the receipt address.
const MaxReadReceiptAddress = 254

// DefaultReadReceiptSettings is a shop's before it changed them: ask, to
// the sender's address.
func DefaultReadReceiptSettings() ReadReceiptSettings {
	return ReadReceiptSettings{Ask: true}
}

// Normalized is s with the address trimmed.
func (s ReadReceiptSettings) Normalized() ReadReceiptSettings {
	s.Address = strings.TrimSpace(s.Address)
	return s
}

// Validate checks the address is empty or one plain address.
func (s ReadReceiptSettings) Validate() error {
	if s.Address != "" && (len(s.Address) > MaxReadReceiptAddress || !settings.ValidEmail(s.Address)) {
		return ErrReadReceiptAddress
	}
	return nil
}

// ReceiptTo is the address an email of a kind that asks (see
// AsksReadReceipt) asks its read receipt to, going out from sender; ""
// asks for none.
func (s ReadReceiptSettings) ReceiptTo(asks bool, sender string) string {
	if !asks || !s.Ask {
		return ""
	}
	if s.Address != "" {
		return s.Address
	}
	return sender
}

type ReadReceiptSettingsRepository interface {
	// Get is the tenant's settings in ctx; a shop without any has the
	// defaults.
	Get(ctx context.Context) (ReadReceiptSettings, error)
	Save(ctx context.Context, s ReadReceiptSettings) error
}

// ReadReceipt is a message disposition notification (RFC 8098) as it
// came back: which email it is about and what the recipient's mail app
// says happened to it.
type ReadReceipt struct {
	// OriginalMessageID is the Message-ID of the email it is about.
	OriginalMessageID string
	// Disposition is the disposition type, lower case: displayed,
	// deleted, dispatched, processed...
	Disposition string
	// FinalRecipient is the mailbox that got the email; OriginalRecipient
	// the address it was sent to, when the receipt says.
	FinalRecipient    string
	OriginalRecipient string
	// Date is when the receipt was written; zero when it does not say.
	Date time.Time
}

// DispositionDisplayed is the one disposition that counts as read.
const DispositionDisplayed = "displayed"

// Displayed reports the email was shown to its recipient; any other
// disposition (deleted...) is not read.
func (r ReadReceipt) Displayed() bool {
	return strings.EqualFold(r.Disposition, DispositionDisplayed)
}

// IsFrom reports the receipt is from recipient: its original or its
// final recipient.
func (r ReadReceipt) IsFrom(recipient string) bool {
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return false
	}
	return strings.EqualFold(recipient, r.OriginalRecipient) || strings.EqualFold(recipient, r.FinalRecipient)
}

// SentMessageRef is an email the shop sent, found by its Message-ID: a
// saved message or a document's send, and the one address that email
// went to.
type SentMessageRef struct {
	ID        string
	Source    SentEmailSource
	Recipient string
}

// SentEmailRead is a sent email read by one of its recipients.
type SentEmailRead struct {
	Recipient string
	At        time.Time
}

// MessageRead is a read receipt kept for one email.
type MessageRead struct {
	MessageID string
	Sent      SentMessageRef
	At        time.Time
}

// ReceiptOutcome is what a read receipt did.
type ReceiptOutcome string

const (
	// ReceiptMarkedRead marked the email read.
	ReceiptMarkedRead ReceiptOutcome = "read"
	// ReceiptAlreadyRead: the email was read before; nothing changed.
	ReceiptAlreadyRead ReceiptOutcome = "already_read"
	// ReceiptNotDisplayed: the receipt says deleted or anything other
	// than displayed; not read.
	ReceiptNotDisplayed ReceiptOutcome = "not_displayed"
	// ReceiptUnknownMessage: the shop sent no email with that Message-ID.
	ReceiptUnknownMessage ReceiptOutcome = "unknown_message"
	// ReceiptOtherRecipient: the receipt is not from whom the email went
	// to.
	ReceiptOtherRecipient ReceiptOutcome = "other_recipient"
)

type ReadReceiptRepository interface {
	// FindSent is the email the shop in ctx sent with messageID (a saved
	// message or a document's send) and its recipient; nil when none.
	FindSent(ctx context.Context, messageID string) (*SentMessageRef, error)
	// MarkRead keeps r; false when that email was read before (the first
	// read stands, nothing changes).
	MarkRead(ctx context.Context, r MessageRead) (bool, error)
}

var ErrReadReceiptAddress = errs.New("READ_RECEIPT_ADDRESS", "read receipts go to one plain, valid email address")
