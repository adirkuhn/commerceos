package shipping_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/shipping"
)

func postShipment(t *testing.T, createErr error) *httptest.ResponseRecorder {
	t.Helper()
	create := &stubCreateShipment{err: createErr}
	h := shippinghandler.NewHandler(&stubConnect{}, &stubRegisterWebhook{}, &stubGetSettings{}, &stubUpdateSettings{}, &stubUpsertOverride{}, create, &stubGetLabel{}, &stubListShipments{}, &stubExportMyParcelOrder{}, &stubListTrackingEvents{}, &stubRefreshTracking{}, &stubLookupAddress{}, &stubCancelShipment{}, &stubGetDeliveryEstimate{}, nil, nil, &stubGetShipment{})
	body, _ := json.Marshal(map[string]any{
		"sales_order_id": "11111111-1111-1111-1111-111111111111",
		"connection_id":  "22222222-2222-2222-2222-222222222222",
		"carrier":        1,
		"recipient":      map[string]any{"person": "Jane", "street": "Damrak", "city": "Amsterdam", "cc": "NL", "email": "jane@example.com"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/shipping/shipments", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	newTestRouter(h).ServeHTTP(w, req)
	return w
}

func TestCreateShipment_422ForAnOwnDeliveryOrder(t *testing.T) {
	w := postShipment(t, fmt.Errorf("createShipment: %w", omsDomain.ErrOwnDeliveryNoCarrierLabel))

	require.Equal(t, http.StatusUnprocessableEntity, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "OWN_DELIVERY_NO_CARRIER_LABEL")
}

func TestCreateShipment_404ForAMissingOrder(t *testing.T) {
	w := postShipment(t, fmt.Errorf("createShipment: %w", omsDomain.ErrSalesOrderNotFound))

	assert.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}
