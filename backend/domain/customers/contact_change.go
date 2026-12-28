package customers

import (
	"context"
	"time"
)

// Contact fields a ContactChange can be about.
const (
	ContactFieldTrackingChannel = "tracking_channel"
	ContactFieldPhone           = "phone_e164"
	ContactFieldEmail           = "email"
	// ContactFieldWhatsApp is whether WhatsApp is used: WhatsAppConfirmed
	// or WhatsAppStopped.
	ContactFieldWhatsApp = "whatsapp"
)

// The values of a ContactFieldWhatsApp change.
const (
	WhatsAppConfirmed = "confirmed"
	WhatsAppStopped   = "stopped"
)

// ContactChange is one change of a customer's contact details or
// preferences (#344): who made it, when, and the value before and after.
type ContactChange struct {
	ID         string
	TenantID   string
	CustomerID string
	Field      string
	OldValue   string
	NewValue   string
	// Actor is the user who made it, "customer" when the customer did.
	Actor     string
	CreatedAt time.Time
}

// ContactChangeRepository keeps a customer's contact changes.
type ContactChangeRepository interface {
	Add(ctx context.Context, c *ContactChange) error
	// ListByCustomer is the customer's changes, newest first.
	ListByCustomer(ctx context.Context, customerID string) ([]ContactChange, error)
}
