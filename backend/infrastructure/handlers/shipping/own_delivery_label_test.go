package shipping_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	shippinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/shipping"
)

type stubOwnDeliveryLabel struct {
	out        *shippingDomain.Shipment
	err        error
	gotOrderID string
}

func (s *stubOwnDeliveryLabel) Execute(_ context.Context, salesOrderID, _ string) (*shippingDomain.Shipment, error) {
	s.gotOrderID = salesOrderID
	return s.out, s.err
}

const ownLabelOrderID = "11111111-1111-1111-1111-111111111111"

func postOwnLabel(t *testing.T, uc *stubOwnDeliveryLabel) *httptest.ResponseRecorder {
	t.Helper()
	h := shippinghandler.NewHandler(&stubConnect{}, &stubRegisterWebhook{}, &stubGetSettings{}, &stubUpdateSettings{}, &stubUpsertOverride{}, &stubCreateShipment{}, &stubGetLabel{}, &stubListShipments{}, &stubExportMyParcelOrder{}, &stubListTrackingEvents{}, &stubRefreshTracking{}, &stubLookupAddress{}, &stubCancelShipment{}, &stubGetDeliveryEstimate{}, nil, nil)
	if uc != nil {
		h.WithOwnDeliveryLabel(uc)
	}
	w := httptest.NewRecorder()
	newTestRouter(h).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/shipping/sales-orders/"+ownLabelOrderID+"/own-delivery-label", nil))
	return w
}

func TestCreateOwnDeliveryLabel_201WithTheShipment(t *testing.T) {
	uc := &stubOwnDeliveryLabel{out: &shippingDomain.Shipment{
		ID: "33333333-3333-3333-3333-333333333333", SalesOrderID: ownLabelOrderID, ConnectionID: shippingDomain.OwnDeliveryConnectionID,
		Carrier: shippingDomain.CarrierOwnDelivery, Barcode: "OWN29371", LabelFormat: shippingDomain.LabelFormatPDF,
	}}

	w := postOwnLabel(t, uc)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, ownLabelOrderID, uc.gotOrderID)
	assert.Contains(t, w.Body.String(), `"barcode":"OWN29371"`)
	assert.Contains(t, w.Body.String(), `"carrier":9001`)
}

func TestCreateOwnDeliveryLabel_errors(t *testing.T) {
	notOwn := postOwnLabel(t, &stubOwnDeliveryLabel{err: fmt.Errorf("createOwnDeliveryLabel: %w", shippingDomain.ErrNotOwnDelivery)})
	assert.Equal(t, http.StatusUnprocessableEntity, notOwn.Code)
	assert.Contains(t, notOwn.Body.String(), "SHIPPING_NOT_OWN_DELIVERY")

	missing := postOwnLabel(t, &stubOwnDeliveryLabel{err: omsDomain.ErrSalesOrderNotFound})
	assert.Equal(t, http.StatusNotFound, missing.Code)

	assert.Equal(t, http.StatusNotFound, postOwnLabel(t, nil).Code, "not wired")
}
