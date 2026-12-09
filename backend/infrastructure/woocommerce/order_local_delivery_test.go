package woocommerce

import (
	"testing"

	wc "github.com/adirkuhn/go-woocommerce-api"
	"github.com/stretchr/testify/assert"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

func TestToWooOrder_readsTheBookedLocalDelivery(t *testing.T) {
	result := toWooOrder(wc.Order{ID: 27500, MetaData: []wc.MetaData{
		{Key: "_billing_house_number", Value: "12"},
		{Key: "_cb_frozen_delivery_date", Value: "2026-12-12"},
		{Key: "_cb_frozen_delivery_slot", Value: "09:00-22:00"},
		{Key: "_cb_frozen_delivery_presence_confirmed", Value: "2026-12-08T14:05:00+00:00"},
		{Key: "_cb_frozen_delivery_reminder_sent", Value: "2026-12-11T09:00:00+00:00"},
	}})

	assert.Equal(t, integrationsDomain.WooLocalDelivery{
		Date: "2026-12-12", Slot: "09:00-22:00", PresenceConfirmedAt: "2026-12-08T14:05:00+00:00",
	}, result.LocalDelivery)
}

func TestToWooOrder_noDeliveryMetaLeavesItEmpty(t *testing.T) {
	result := toWooOrder(wc.Order{ID: 27501, MetaData: []wc.MetaData{{Key: "_billing_house_number", Value: "12"}}})

	assert.Equal(t, integrationsDomain.WooLocalDelivery{}, result.LocalDelivery)
}

func TestToWooOrder_nonStringDeliveryMetaIsIgnored(t *testing.T) {
	result := toWooOrder(wc.Order{ID: 27502, MetaData: []wc.MetaData{
		{Key: "_cb_frozen_delivery_date", Value: map[string]any{"oops": true}},
	}})

	assert.Equal(t, "", result.LocalDelivery.Date)
}
