package shipping_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
)

// #387: the shipment shows the expected delivery time in the delivery
// address's own zone; without one, none.
func TestGetShipment_showsTheDeliveryWindow(t *testing.T) {
	w, ok := deliverywindow.New(time.Date(2026, 7, 15, 15, 15, 0, 0, time.UTC), time.Date(2026, 7, 15, 17, 45, 0, 0, time.UTC),
		"expected", "Europe/Amsterdam")
	require.True(t, ok)
	get := &stubGetShipment{out: &shippingDomain.Shipment{ID: shipmentID, SalesOrderID: "order-1", DeliveryWindow: &w}}

	res := getShipment(newTestRouter(newGetShipmentHandler(get)), "")

	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	assert.Contains(t, res.Body.String(),
		`"delivery_window":{"end":"2026-07-15T19:45:00+02:00","start":"2026-07-15T17:15:00+02:00","time_zone":"Europe/Amsterdam","type":"expected"}`)

	get.out.DeliveryWindow = nil
	res = getShipment(newTestRouter(newGetShipmentHandler(get)), "")
	assert.NotContains(t, res.Body.String(), "delivery_window")
}
