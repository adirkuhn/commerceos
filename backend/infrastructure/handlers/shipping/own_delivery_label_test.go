package shipping_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	shippinghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/shipping"
)

type stubOwnDeliveryLabel struct {
	out        *shippingDomain.Shipment
	err        error
	gotOrderID string
	got        appshipping.CreateOwnDeliveryLabelInput
}

func (s *stubOwnDeliveryLabel) Execute(_ context.Context, in appshipping.CreateOwnDeliveryLabelInput) (*shippingDomain.Shipment, error) {
	s.gotOrderID, s.got = in.SalesOrderID, in
	return s.out, s.err
}

const ownLabelOrderID = "11111111-1111-1111-1111-111111111111"

func postOwnLabel(t *testing.T, uc *stubOwnDeliveryLabel) *httptest.ResponseRecorder {
	t.Helper()
	return postOwnLabelBody(t, uc, "")
}

func postOwnLabelBody(t *testing.T, uc *stubOwnDeliveryLabel, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := shippinghandler.NewHandler(&stubConnect{}, &stubRegisterWebhook{}, &stubGetSettings{}, &stubUpdateSettings{}, &stubUpsertOverride{}, &stubCreateShipment{}, &stubGetLabel{}, &stubListShipments{}, &stubExportMyParcelOrder{}, &stubListTrackingEvents{}, &stubRefreshTracking{}, &stubLookupAddress{}, &stubCancelShipment{}, &stubGetDeliveryEstimate{}, nil, nil, &stubGetShipment{})
	if uc != nil {
		h.WithOwnDeliveryLabel(uc)
	}
	w := httptest.NewRecorder()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/shipping/sales-orders/"+ownLabelOrderID+"/own-delivery-label", r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	newTestRouter(h).ServeHTTP(w, req)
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
	notOwn := postOwnLabel(t, &stubOwnDeliveryLabel{err: fmt.Errorf("createOwnDeliveryLabel: %w", shippingDomain.ErrOwnDeliveryOff)})
	assert.Equal(t, http.StatusUnprocessableEntity, notOwn.Code)
	assert.Contains(t, notOwn.Body.String(), "SHIPPING_OWN_DELIVERY_OFF")

	missing := postOwnLabel(t, &stubOwnDeliveryLabel{err: omsDomain.ErrSalesOrderNotFound})
	assert.Equal(t, http.StatusNotFound, missing.Code)

	assert.Equal(t, http.StatusNotFound, postOwnLabel(t, nil).Code, "not wired")
}

func TestCreateOwnDeliveryLabel_withoutABodyUsesTheOrdersAddress(t *testing.T) {
	uc := &stubOwnDeliveryLabel{out: &shippingDomain.Shipment{ID: "33333333-3333-3333-3333-333333333333"}}

	w := postOwnLabel(t, uc)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Nil(t, uc.got.Recipient)
}

func TestCreateOwnDeliveryLabel_passesTheConfirmedAddress(t *testing.T) {
	uc := &stubOwnDeliveryLabel{out: &shippingDomain.Shipment{ID: "33333333-3333-3333-3333-333333333333"}}

	w := postOwnLabelBody(t, uc, `{"recipient":{"person":"J. Doe","company":"Acme","street":"Damrak","number":"12","number_suffix":"A","postal_code":"1012 AB","city":"Amsterdam","cc":"NL","phone":"+3161"}}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.NotNil(t, uc.got.Recipient)
	assert.Equal(t, appshipping.RecipientInput{
		Person: "J. Doe", Company: "Acme", Street: "Damrak", Number: "12", NumberSuffix: "A",
		PostalCode: "1012 AB", City: "Amsterdam", CC: "NL", Phone: "+3161",
	}, *uc.got.Recipient)
}

func TestCreateOwnDeliveryLabel_badBodyAndIncompleteAddressAre400(t *testing.T) {
	assert.Equal(t, http.StatusBadRequest, postOwnLabelBody(t, &stubOwnDeliveryLabel{}, `{"recipient":`).Code)

	incomplete := postOwnLabelBody(t, &stubOwnDeliveryLabel{err: fmt.Errorf("createOwnDeliveryLabel: %w", shippingDomain.ErrMissingRecipient)}, `{"recipient":{"person":"","street":"","city":"","cc":""}}`)
	assert.Equal(t, http.StatusBadRequest, incomplete.Code, incomplete.Body.String())
	assert.Contains(t, incomplete.Body.String(), "SHIPMENT_RECIPIENT_INCOMPLETE")
}

func TestCreateOwnDeliveryLabel_passesThePackageCount(t *testing.T) {
	uc := &stubOwnDeliveryLabel{out: &shippingDomain.Shipment{ID: "33333333-3333-3333-3333-333333333333"}}

	w := postOwnLabelBody(t, uc, `{"packages":3}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, 3, uc.got.Packages)
}

func TestCreateOwnDeliveryLabel_aPackageCountOutOfRangeIs400(t *testing.T) {
	w := postOwnLabelBody(t, &stubOwnDeliveryLabel{err: fmt.Errorf("createOwnDeliveryLabel: %w", shippingDomain.ErrOwnLabelPackages)}, `{"packages":99}`)

	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "SHIPPING_OWN_LABEL_PACKAGES")
}
