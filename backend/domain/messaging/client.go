// Package messaging holds the shared port for sending an outbound message
// on any channel (email, SMS, WhatsApp, ...) -- a generic capability, not
// scoped to one channel or one third-party provider. This supersedes the
// former domain/email package: every channel's message is the same shape,
// so a caller that just wants to notify a customer depends on one
// interface regardless of which channel ends up carrying it.
package messaging

import "context"

// Channel identifies which transport a Message travels over. Concrete
// Client implementations validate the Channel matches what they carry
// (e.g. the SMTP client rejects anything but ChannelEmail) so a message
// built for the wrong channel fails loudly instead of being silently
// misdelivered.
type Channel string

const (
	ChannelEmail    Channel = "email"
	ChannelSMS      Channel = "sms"
	ChannelWhatsApp Channel = "whatsapp"
)

// Message is a single outbound message. Subject/HTMLBody/Attachments are
// email-only; Body is the plain-text payload SMS/WhatsApp implementations
// send. No templates: callers render their own text.
type Message struct {
	Channel  Channel
	To       string
	Subject  string
	HTMLBody string
	Body     string
	// Attachments go with an email, such as an invoice's PDF.
	Attachments []Attachment
	// FromName, FromAddress and ReplyTo say who an email is from, such as
	// one of the shop's sender identities; empty sends as the connection
	// does (see SenderHeaders).
	FromName    string
	FromAddress string
	ReplyTo     string
	// MessageID is the email's Message-ID ("<id@domain>"), kept with the
	// sent message so a read receipt can be matched to it; empty gets a
	// new one when it is sent (see NewMessageID).
	MessageID string
	// ReceiptTo, when set, asks the customer's mail app for a read
	// receipt to this address (Disposition-Notification-To, RFC 8098).
	ReceiptTo string
	// Kept is how the shop's sent-message history keeps this message
	// (see application/messagecenter.KeptClient); it is not sent.
	Kept Kept
}

// LinkNotKept stands for a working link (sign-in, confirmation) in the
// copy of an email the sent-message history keeps.
const LinkNotKept = "#link-not-kept"

// Kept links a message to what it is about in the sent-message history,
// and can keep other words than those sent.
type Kept struct {
	SalesOrderID string
	CustomerID   string
	// Body, when set, is kept instead of the message's own: a sign-in
	// email is kept without its working link.
	Body string
}

// Attachment is a file sent with an email.
type Attachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Client sends one Message. Implementations must fail loudly on a
// non-2xx/non-accepted response from the underlying transport rather than
// silently dropping it -- there is no outbox/retry for messaging today, so
// a swallowed error here means the recipient never finds out.
type Client interface {
	Send(ctx context.Context, msg Message) error
}

// EmailClientFactory builds a Client scoped to one tenant's own connected
// email integration (see domain/integrations.ProviderEmail) -- same DI
// shape as integrations.EvolutionAPIClientFactory: the use case that needs
// a per-tenant email client (application/messagecenter's automation
// engine) never constructs a concrete smtp.Client itself. Unlike
// EvolutionAPIClientFactory there's no per-provider dispatch here (only
// one Client implementation exists, infrastructure/messaging/smtp) --
// still a factory, not a direct constructor call, so this package stays
// free of an infrastructure import.
type EmailClientFactory interface {
	NewClient(host, port, username, password, from string) Client
}
