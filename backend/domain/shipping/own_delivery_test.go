package shipping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

func TestOwnDeliveryCarrier_neverCollidesWithACarrierID(t *testing.T) {
	assert.GreaterOrEqual(t, int(shippingDomain.CarrierOwnDelivery), 9000, "MyParcel carrier ids are small numbers")
	assert.Equal(t, "Own delivery", shippingDomain.CarrierOwnDelivery.String())
}

func TestOwnDeliveryBarcode(t *testing.T) {
	assert.Equal(t, "OWN29371", shippingDomain.OwnDeliveryBarcode("29371", 1), "the first label is the order number")
	assert.Equal(t, "OWN29371-2", shippingDomain.OwnDeliveryBarcode("29371", 2), "a new label after a cancelled one counts up")
	assert.Equal(t, "OWNCO-12", shippingDomain.OwnDeliveryBarcode(" co 12 ", 1), "upper case, no spaces: Code128-safe and scannable")
}

func TestShipment_IsOwnDelivery(t *testing.T) {
	assert.True(t, shippingDomain.Shipment{Carrier: shippingDomain.CarrierOwnDelivery}.IsOwnDelivery())
	assert.False(t, shippingDomain.Shipment{Carrier: shippingDomain.CarrierPostNL}.IsOwnDelivery())
}
