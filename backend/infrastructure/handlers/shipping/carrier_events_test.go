package shipping_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/domain/tracking"
	shippinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/shipping"
)

type stubReadCarrierEvents struct {
	result []tracking.Event
	err    error
	gotID  string
}

func (s *stubReadCarrierEvents) Execute(_ context.Context, id string) ([]tracking.Event, error) {
	s.gotID = id
	return s.result, s.err
}

func carrierEventsHandler(uc *stubReadCarrierEvents) *shippinghandler.Handler {
	h := shippinghandler.NewHandler(&stubConnect{}, &stubRegisterWebhook{}, &stubGetSettings{}, &stubUpdateSettings{}, &stubUpsertOverride{}, &stubCreateShipment{}, &stubGetLabel{}, &stubListShipments{}, &stubExportMyParcelOrder{}, &stubListTrackingEvents{}, &stubRefreshTracking{}, &stubLookupAddress{}, &stubCancelShipment{}, &stubGetDeliveryEstimate{}, nil, nil, &stubGetShipment{})
	if uc != nil {
		h.WithCarrierEvents(uc)
	}
	return h
}

const carrierEventsPath = "/api/v1/shipping/shipments/11111111-1111-1111-1111-111111111111/carrier-events"

func get(h *shippinghandler.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	newTestRouter(h).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

// #407: the carrier's events as the contract says, newest first.
func TestListShipmentCarrierEvents_200(t *testing.T) {
	uc := &stubReadCarrierEvents{result: []tracking.Event{
		{Code: "J02", Status: 8, Description: "Zending beschikbaar op PostNL locatie", Place: "Corner shop", At: time.Date(2026, 12, 30, 15, 48, 55, 0, time.UTC)},
	}}

	w := get(carrierEventsHandler(uc), carrierEventsPath)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", uc.gotID)
	assert.JSONEq(t, `{"data":[{"code":"J02","status":8,"description":"Zending beschikbaar op PostNL locatie","place":"Corner shop","occurred_at":"2026-12-30T15:48:55Z"}],"error":null}`, w.Body.String())
}

func TestListShipmentCarrierEvents_emptyIsAList(t *testing.T) {
	w := get(carrierEventsHandler(&stubReadCarrierEvents{}), carrierEventsPath)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[],"error":null}`, w.Body.String())
}

func TestListShipmentCarrierEvents_404(t *testing.T) {
	w := get(carrierEventsHandler(&stubReadCarrierEvents{err: shippingDomain.ErrShipmentNotFound}), carrierEventsPath)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestListShipmentCarrierEvents_400OnABadID(t *testing.T) {
	w := get(carrierEventsHandler(&stubReadCarrierEvents{}), "/api/v1/shipping/shipments/not-a-uuid/carrier-events")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// The shipment carries the pickup point with its one-line address.
func TestGetShipment_pickupPoint(t *testing.T) {
	h := shippinghandler.NewHandler(&stubConnect{}, &stubRegisterWebhook{}, &stubGetSettings{}, &stubUpdateSettings{}, &stubUpsertOverride{}, &stubCreateShipment{}, &stubGetLabel{}, &stubListShipments{}, &stubExportMyParcelOrder{}, &stubListTrackingEvents{}, &stubRefreshTracking{}, &stubLookupAddress{}, &stubCancelShipment{}, &stubGetDeliveryEstimate{}, nil, nil,
		&stubGetShipment{out: &shippingDomain.Shipment{ID: "s-1", PickupPoint: &tracking.Address{Name: "Corner shop", Street: "Main street", Number: "12", PostalCode: "1234 AB", City: "ENSCHEDE", Country: "NL"}}})

	w := get(h, "/api/v1/shipping/shipments/11111111-1111-1111-1111-111111111111")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"pickup_point":{"address_line":"Main street 12, 1234 AB ENSCHEDE","city":"ENSCHEDE","country":"NL","map_url":"https://www.google.com/maps/search/?api=1\u0026query=Corner+shop%2C+Main+street+12%2C+1234+AB+ENSCHEDE","name":"Corner shop","number":"12","number_suffix":"","postal_code":"1234 AB","street":"Main street"}`)
}
