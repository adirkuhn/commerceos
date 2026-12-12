package shipping_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/shipping"
)

func TestParseHandoverHandler(t *testing.T) {
	courier, err := shipping.ParseHandoverHandler("courier:11111111-1111-1111-1111-111111111111")
	require.NoError(t, err)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", courier.CourierID)
	assert.True(t, courier.IsCourier())
	assert.Equal(t, "courier:11111111-1111-1111-1111-111111111111", courier.String())

	dpd, err := shipping.ParseHandoverHandler("carrier:dpd")
	require.NoError(t, err)
	assert.Equal(t, shipping.CarrierKeyDPD, dpd.Carrier)
	assert.False(t, dpd.IsCourier())
	assert.Equal(t, "carrier:dpd", dpd.String())

	for _, bad := range []string{"", "dpd", "carrier:", "courier:", "carrier:own", "carrier:gls", "carrier:c-snel", "courier:not-a-uuid", "truck:1"} {
		_, err := shipping.ParseHandoverHandler(bad)
		assert.ErrorIs(t, err, shipping.ErrHandoverHandlerInvalid, bad)
	}
}

func TestHandoverHandler_takesTheLabelsOfItsCarrier(t *testing.T) {
	dhl, _ := shipping.ParseHandoverHandler("carrier:dhl")
	assert.ElementsMatch(t, []shipping.Carrier{shipping.CarrierDHLForYou, shipping.CarrierDHLParcelConnect, shipping.CarrierDHLEuroplus}, dhl.LabelCarriers())
	assert.True(t, dhl.Takes(shipping.CarrierDHLEuroplus))
	assert.False(t, dhl.Takes(shipping.CarrierPostNL))

	courier, _ := shipping.ParseHandoverHandler("courier:11111111-1111-1111-1111-111111111111")
	assert.Equal(t, []shipping.Carrier{shipping.CarrierOwnDelivery}, courier.LabelCarriers())
	assert.True(t, courier.Takes(shipping.CarrierOwnDelivery))
	assert.False(t, courier.Takes(shipping.CarrierDPD))
}

func TestCarrierKeyOf(t *testing.T) {
	for c, want := range map[shipping.Carrier]shipping.CarrierKey{
		shipping.CarrierPostNL: shipping.CarrierKeyPostNL, shipping.CarrierDPD: shipping.CarrierKeyDPD,
		shipping.CarrierDHLParcelConnect: shipping.CarrierKeyDHL, shipping.CarrierUPSExpressSaver: shipping.CarrierKeyUPS,
		shipping.CarrierBpost: shipping.CarrierKeyBpost, shipping.CarrierOwnDelivery: shipping.CarrierKeyOwn,
	} {
		got, ok := shipping.CarrierKeyOf(c)
		assert.True(t, ok)
		assert.Equal(t, want, got, c)
	}
	_, ok := shipping.CarrierKeyOf(shipping.Carrier(77))
	assert.False(t, ok)
}

func TestHandoverPackage_checkFor(t *testing.T) {
	courierID := "11111111-1111-1111-1111-111111111111"
	courier, _ := shipping.ParseHandoverHandler("courier:" + courierID)
	postnl, _ := shipping.ParseHandoverHandler("carrier:postnl")
	ready := shipping.HandoverPackage{ShipmentID: "sh-1", Carrier: shipping.CarrierPostNL, Packed: true}

	assert.NoError(t, ready.CheckFor(postnl))
	assert.ErrorIs(t, ready.CheckFor(courier), shipping.ErrHandoverWrongCarrier)

	handed := ready
	handed.HandedOver = true
	assert.ErrorIs(t, handed.CheckFor(postnl), shipping.ErrHandoverAlreadyHandedOver)

	cancelled := ready
	cancelled.OrderCancelled = true
	assert.ErrorIs(t, cancelled.CheckFor(postnl), shipping.ErrHandoverOrderCancelled)

	unpacked := ready
	unpacked.Packed = false
	assert.ErrorIs(t, unpacked.CheckFor(postnl), shipping.ErrHandoverNotPacked)

	own := shipping.HandoverPackage{ShipmentID: "sh-2", Carrier: shipping.CarrierOwnDelivery, Packed: true}
	assert.NoError(t, own.CheckFor(courier), "no courier yet")
	own.CourierID = courierID
	assert.NoError(t, own.CheckFor(courier), "this courier")
	own.CourierID = "22222222-2222-2222-2222-222222222222"
	assert.ErrorIs(t, own.CheckFor(courier), shipping.ErrHandoverOtherCourier)
}

func TestNewHandover(t *testing.T) {
	postnl, _ := shipping.ParseHandoverHandler("carrier:postnl")
	pkgs := []shipping.HandoverPackage{
		{ShipmentID: "sh-1", SalesOrderID: "so-1", OrderNumber: "1", Carrier: shipping.CarrierPostNL, Packed: true},
		{ShipmentID: "sh-2", SalesOrderID: "so-2", OrderNumber: "2", Carrier: shipping.CarrierPostNL, Packed: true},
	}

	h, err := shipping.NewHandover(postnl, pkgs, "user-1")
	require.NoError(t, err)
	assert.Equal(t, postnl, h.Handler)
	assert.Equal(t, "user-1", h.CreatedBy)
	assert.Len(t, h.Items, 2)
	assert.Equal(t, []string{"so-1", "so-2"}, h.SalesOrderIDs())

	_, err = shipping.NewHandover(postnl, nil, "user-1")
	assert.ErrorIs(t, err, shipping.ErrHandoverEmpty)

	wrong := append(pkgs, shipping.HandoverPackage{ShipmentID: "sh-3", Carrier: shipping.CarrierDPD, Packed: true})
	_, err = shipping.NewHandover(postnl, wrong, "user-1")
	assert.ErrorIs(t, err, shipping.ErrHandoverWrongCarrier)

	twice := append(pkgs, pkgs[0])
	h, err = shipping.NewHandover(postnl, twice, "user-1")
	require.NoError(t, err)
	assert.Len(t, h.Items, 2, "a package scanned twice goes in once")
}
