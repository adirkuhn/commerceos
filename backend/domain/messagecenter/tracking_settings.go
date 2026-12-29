package messagecenter

import "context"

// TrackingSettings is which orders a shop's parcel messages (#343) and
// refund messages (#342) go out for besides its own: a sales channel that
// tells its customers itself is left out, so nobody hears it twice.
type TrackingSettings struct {
	TenantID string
	// WooCommerce: the shop's WooCommerce orders get the parcel messages
	// too. Off until the shop switches it on (WooCommerce usually emails
	// its own).
	WooCommerce bool
	// WooCommerceRefunds: the shop's WooCommerce orders get the refund
	// messages too. Off until the shop switches it on (WooCommerce emails
	// its own refunds).
	WooCommerceRefunds bool
}

// ChannelTellsCustomer reports whether the sales channel an order came
// from (its source) tells the customer about the parcel itself: Bol
// always, WooCommerce unless the shop switched its messages on.
func (s TrackingSettings) ChannelTellsCustomer(source string) bool {
	switch source {
	case "bol":
		return true
	case "woocommerce":
		return !s.WooCommerce
	}
	return false
}

// ChannelTellsRefund reports whether the sales channel an order came from
// tells the customer about a refund itself: Bol always, WooCommerce unless
// the shop switched its refund messages on.
func (s TrackingSettings) ChannelTellsRefund(source string) bool {
	switch source {
	case "bol":
		return true
	case "woocommerce":
		return !s.WooCommerceRefunds
	}
	return false
}

// TrackingSettingsRepository keeps a shop's TrackingSettings.
type TrackingSettingsRepository interface {
	// Get is the shop's settings; the defaults when it never saved any.
	Get(ctx context.Context) (TrackingSettings, error)
	Save(ctx context.Context, s TrackingSettings) error
}
