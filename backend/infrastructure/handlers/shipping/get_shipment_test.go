package shipping_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genshipping "github.com/adirkuhn/commerceos/api/shipping"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	shippinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubGetShipment struct {
	out   *shippingDomain.Shipment
	err   error
	gotID string
}

func (s *stubGetShipment) Execute(_ context.Context, id string) (*shippingDomain.Shipment, error) {
	s.gotID = id
	return s.out, s.err
}

const (
	shipmentJWTSecret = "s"
	shipmentID        = "5b8f0a52-3c1e-4f7a-9d2b-6e4c8a1f0b3d"
	shipmentPath      = "/api/v1/shipping/shipments/" + shipmentID
)

func newGetShipmentHandler(get *stubGetShipment) *shippinghandler.Handler {
	return shippinghandler.NewHandler(&stubConnect{}, &stubRegisterWebhook{}, &stubGetSettings{}, &stubUpdateSettings{}, &stubUpsertOverride{}, &stubCreateShipment{}, &stubGetLabel{}, &stubListShipments{}, &stubExportMyParcelOrder{}, &stubListTrackingEvents{}, &stubRefreshTracking{}, &stubLookupAddress{}, &stubCancelShipment{}, &stubGetDeliveryEstimate{}, nil, nil, get)
}

// newSecuredShipmentRouter mounts the shipping routes behind the JWT check,
// as cmd/api does (shipping reads have no role or module limit).
func newSecuredShipmentRouter(get *stubGetShipment) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(shipmentJWTSecret)))
	genshipping.RegisterHandlersWithOptions(g, newGetShipmentHandler(get), genshipping.GinServerOptions{})
	return r
}

func shipmentBearer(t *testing.T, role middleware.Role) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "8d0c3f4e-1a2b-4c5d-9e8f-7a6b5c4d3e2f", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(shipmentJWTSecret))
	require.NoError(t, err)
	return "Bearer " + tok
}

func getShipment(r *gin.Engine, auth string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, shipmentPath, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestGetShipment_returnsTheShipment(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	get := &stubGetShipment{out: &shippingDomain.Shipment{
		ID: shipmentID, SalesOrderID: "order-1", ConnectionID: "conn-1", Carrier: shippingDomain.CarrierPostNL, Barcode: "3SEXAMPLE1",
		Status: 3, StatusMain: "registered", TrackingURL: "https://example.com/track", LabelFormat: "pdf", CreatedAt: at,
		RecipientPerson: "Example Person", RecipientStreet: "Example street", RecipientCity: "Utrecht", RecipientCC: "NL",
	}}

	w := getShipment(newTestRouter(newGetShipmentHandler(get)), "")

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, shipmentID, get.gotID)
	assert.Contains(t, w.Body.String(), `"barcode":"3SEXAMPLE1"`)
	assert.Contains(t, w.Body.String(), `"sales_order_id":"order-1"`)
	assert.Contains(t, w.Body.String(), `"tracking_url":"https://example.com/track"`)
}

func TestGetShipment_unknownShipmentIs404(t *testing.T) {
	w := getShipment(newTestRouter(newGetShipmentHandler(&stubGetShipment{err: shippingDomain.ErrShipmentNotFound})), "")

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "SHIPMENT_NOT_FOUND")
}

func TestGetShipment_otherErrorsAre500(t *testing.T) {
	w := getShipment(newTestRouter(newGetShipmentHandler(&stubGetShipment{err: errors.New("db down")})), "")

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "db down")
}

func TestGetShipment_needsAToken(t *testing.T) {
	get := &stubGetShipment{out: &shippingDomain.Shipment{ID: shipmentID}}

	w := getShipment(newSecuredShipmentRouter(get), "")

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, get.gotID)
}

// Like a sales order's shipment list, any signed-in role may read one
// shipment: no role is refused (403).
func TestGetShipment_isOpenToEveryRole(t *testing.T) {
	for _, role := range []middleware.Role{middleware.RoleCustomerUser, middleware.RoleCustomerAdmin, middleware.RoleCustomerOwner} {
		get := &stubGetShipment{out: &shippingDomain.Shipment{ID: shipmentID}}

		w := getShipment(newSecuredShipmentRouter(get), shipmentBearer(t, role))

		assert.Equal(t, http.StatusOK, w.Code, role)
	}
}
