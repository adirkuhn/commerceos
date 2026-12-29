package integrations

import (
	"context"
	"errors"
	"strings"
)

// WhatsAppLinkState is whether the shop's WhatsApp account is linked to its
// gateway (Evolution GO) right now -- read from the gateway, not from
// whether credentials were saved (#368).
type WhatsAppLinkState string

const (
	WhatsAppLinkLinked      WhatsAppLinkState = "linked"      // the phone is linked: messages go out
	WhatsAppLinkWaitingQR   WhatsAppLinkState = "waiting_qr"  // the gateway waits for the QR code to be scanned
	WhatsAppLinkUnlinked    WhatsAppLinkState = "unlinked"    // no phone linked (logged out, never paired)
	WhatsAppLinkWrongKey    WhatsAppLinkState = "wrong_key"   // the gateway refused the instance key
	WhatsAppLinkUnreachable WhatsAppLinkState = "unreachable" // the gateway did not answer
)

// ErrEvolutionUnauthorized: the gateway refused the key (401).
var ErrEvolutionUnauthorized = errors.New("evolution: key not authorized")

// EvolutionStatus is GET /instance/status, read with the instance's own key.
type EvolutionStatus struct {
	Connected bool // the gateway holds a socket to WhatsApp
	LoggedIn  bool // a phone is linked
}

// EvolutionInstance is one instance as the gateway's admin routes list it
// (they need the gateway's global key): the linked number lives only here.
type EvolutionInstance struct {
	Name             string
	Jid              string // <number>:<device>@s.whatsapp.net; stays stored after unlinking
	LoggedIn         bool
	DisconnectReason string
}

// EvolutionInstanceReader reads one instance's state from its gateway.
// Instance needs the admin key; without one it returns (nil, nil).
type EvolutionInstanceReader interface {
	Status(ctx context.Context) (EvolutionStatus, error)
	Instance(ctx context.Context) (*EvolutionInstance, error)
}

// EvolutionInstanceReaderFactory builds a reader for one connection. An
// empty adminKey means the number and the reason cannot be read.
type EvolutionInstanceReaderFactory interface {
	NewInstanceReader(baseURL, instanceName, apiKey, adminKey string) (EvolutionInstanceReader, error)
}

// WhatsAppLink is the connection's real state, as Integrations ▸ WhatsApp
// shows it. LinkedNumber is set only while linked and only when the admin
// key let the gateway tell it.
type WhatsAppLink struct {
	State        WhatsAppLinkState
	Reason       string // why it is unlinked, when the gateway says
	LinkedNumber string // E.164 without '+'
}

// ReadWhatsAppLink turns the gateway's answers into the link state.
// instance is nil when there is no admin key (or its read failed).
func ReadWhatsAppLink(status EvolutionStatus, statusErr error, instance *EvolutionInstance) WhatsAppLink {
	switch {
	case errors.Is(statusErr, ErrEvolutionUnauthorized):
		return WhatsAppLink{State: WhatsAppLinkWrongKey}
	case statusErr != nil:
		return WhatsAppLink{State: WhatsAppLinkUnreachable}
	case status.LoggedIn:
		link := WhatsAppLink{State: WhatsAppLinkLinked}
		if instance != nil {
			link.LinkedNumber, _ = WhatsAppNumberFromJID(instance.Jid)
		}
		return link
	case status.Connected:
		return WhatsAppLink{State: WhatsAppLinkWaitingQR}
	default:
		link := WhatsAppLink{State: WhatsAppLinkUnlinked}
		if instance != nil {
			link.Reason = instance.DisconnectReason
		}
		return link
	}
}

// CanFill: the saved number is empty and the gateway told the linked one.
// A number staff typed is never overwritten.
func (l WhatsAppLink) CanFill(saved *string) bool {
	return l.LinkedNumber != "" && (saved == nil || *saved == "")
}

// Differs: a number is saved and the linked one is another.
func (l WhatsAppLink) Differs(saved *string) bool {
	return l.LinkedNumber != "" && saved != nil && *saved != "" && *saved != l.LinkedNumber
}

// WhatsAppNumberFromJID reads the phone number from a WhatsApp user jid,
// "<number>[:<device>]@s.whatsapp.net". Groups and hidden-number ids
// (@lid) carry no number.
func WhatsAppNumberFromJID(jid string) (string, bool) {
	user, server, ok := strings.Cut(jid, "@")
	if !ok || server != "s.whatsapp.net" {
		return "", false
	}
	number, _, _ := strings.Cut(user, ":")
	if len(number) < 8 || len(number) > 15 {
		return "", false
	}
	for _, r := range number {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return number, true
}
