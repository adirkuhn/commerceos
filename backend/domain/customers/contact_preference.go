package customers

// TrackingChannel is how a customer wants to be told about their
// shipments (#344). Order, invoice and refund messages are not tracking
// messages and always go by email.
type TrackingChannel string

const (
	TrackingEmail    TrackingChannel = "email"
	TrackingWhatsApp TrackingChannel = "whatsapp"
	TrackingBoth     TrackingChannel = "both"
)

// ParseTrackingChannel reads a tracking channel as sent.
func ParseTrackingChannel(s string) (TrackingChannel, error) {
	switch ch := TrackingChannel(s); ch {
	case TrackingEmail, TrackingWhatsApp, TrackingBoth:
		return ch, nil
	}
	return "", ErrInvalidTrackingChannel
}

// Tracking is the customer's choice, email when they made none.
func (c Customer) Tracking() TrackingChannel {
	if c.TrackingChannel == "" {
		return TrackingEmail
	}
	return c.TrackingChannel
}

// PhoneConfirmed says WhatsApp may be used to reach the customer: they
// have a number and showed it is theirs.
func (c Customer) PhoneConfirmed() bool { return c.PhoneE164 != "" && c.PhoneConfirmedAt != nil }

// Route is which channels one message goes by.
type Route struct {
	Email    bool
	WhatsApp bool
}

// TrackingRoute is how a tracking message reaches the customer.
// whatsappConnected says the shop can send WhatsApp messages;
// templateHasWhatsApp that the message has a WhatsApp text. WhatsApp goes
// when they chose it, their number is confirmed and it can go; email when
// they chose it -- or instead, whenever WhatsApp cannot go, so a customer
// is never left without the message.
func (c Customer) TrackingRoute(whatsappConnected, templateHasWhatsApp bool) Route {
	ch := c.Tracking()
	wantsWhatsApp := ch == TrackingWhatsApp || ch == TrackingBoth
	r := Route{WhatsApp: wantsWhatsApp && c.PhoneConfirmed() && whatsappConnected && templateHasWhatsApp}
	r.Email = ch != TrackingWhatsApp || !r.WhatsApp
	return r
}
