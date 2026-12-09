package woocommerce

import (
	wc "github.com/adirkuhn/go-woocommerce-api"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// The cb-frozen-delivery plugin's order meta keys
// (github.com/adirkuhn/cb-frozen-delivery): the booked day (Y-m-d, shop
// time zone), the time range (HH:MM-HH:MM) and when the customer confirmed
// someone will be home (ISO 8601 UTC). They are the plugin's contract, not
// shop settings.
const (
	metaLocalDeliveryDate     = "_cb_frozen_delivery_date"
	metaLocalDeliverySlot     = "_cb_frozen_delivery_slot"
	metaLocalDeliveryPresence = "_cb_frozen_delivery_presence_confirmed"
)

// toWooLocalDelivery reads only the booked-delivery keys from an order's
// meta_data, as raw strings; parsing and validation are the domain's
// (oms.ParseLocalDelivery). A value that is not a string is ignored.
func toWooLocalDelivery(md []wc.MetaData) integrationsDomain.WooLocalDelivery {
	var out integrationsDomain.WooLocalDelivery
	for _, m := range md {
		value, ok := m.Value.(string)
		if !ok {
			continue
		}
		switch m.Key {
		case metaLocalDeliveryDate:
			out.Date = value
		case metaLocalDeliverySlot:
			out.Slot = value
		case metaLocalDeliveryPresence:
			out.PresenceConfirmedAt = value
		}
	}
	return out
}
