package messagecenter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	mc "github.com/adirkuhn/commerceos/domain/messagecenter"
)

func TestTrackingSettings_ChannelTellsCustomer(t *testing.T) {
	off, on := mc.TrackingSettings{}, mc.TrackingSettings{WooCommerce: true}
	for source, want := range map[string]bool{"internal": false, "pos": false, "": false, "bol": true, "woocommerce": true} {
		assert.Equal(t, want, off.ChannelTellsCustomer(source), source)
	}
	assert.False(t, on.ChannelTellsCustomer("woocommerce"), "switched on for WooCommerce")
	assert.True(t, on.ChannelTellsCustomer("bol"))
}

func TestTrackingSettings_ChannelTellsRefund(t *testing.T) {
	off, on := mc.TrackingSettings{WooCommerce: true}, mc.TrackingSettings{WooCommerceRefunds: true}
	for source, want := range map[string]bool{"internal": false, "pos": false, "": false, "bol": true, "woocommerce": true} {
		assert.Equal(t, want, off.ChannelTellsRefund(source), source)
	}
	assert.False(t, on.ChannelTellsRefund("woocommerce"), "switched on for WooCommerce refunds")
	assert.True(t, on.ChannelTellsCustomer("woocommerce"), "the parcel messages are a switch of their own")
	assert.True(t, on.ChannelTellsRefund("bol"))
}
