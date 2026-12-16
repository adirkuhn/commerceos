package customers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	whatsappDomain "github.com/adirkuhn/commerceos/domain/whatsapp"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
	"github.com/adirkuhn/commerceos/internal/patch"
)

func init() { gin.SetMode(gin.TestMode) }

type stubListCustomers struct {
	out []customersDomain.Customer
	err error
}

func (s *stubListCustomers) Execute(_ context.Context) ([]customersDomain.Customer, error) {
	return s.out, s.err
}

type stubCreateCustomer struct {
	out      *customersDomain.Customer
	err      error
	gotInput appcustomers.CreateCustomerInput
}

func (s *stubCreateCustomer) Execute(_ context.Context, in appcustomers.CreateCustomerInput) (*customersDomain.Customer, error) {
	s.gotInput = in
	if s.err != nil {
		return nil, s.err
	}
	if s.out != nil {
		return s.out, nil
	}
	return &customersDomain.Customer{ID: "customer-1", Email: in.Email}, nil
}

type stubUpdateCustomer struct {
	out      *customersDomain.Customer
	err      error
	gotInput appcustomers.UpdateCustomerInput
}

func (s *stubUpdateCustomer) Execute(_ context.Context, in appcustomers.UpdateCustomerInput) (*customersDomain.Customer, error) {
	s.gotInput = in
	if s.err != nil {
		return nil, s.err
	}
	if s.out != nil {
		return s.out, nil
	}
	return &customersDomain.Customer{ID: in.ID, Email: in.Email.Value}, nil
}

type stubDeleteCustomer struct {
	err   error
	calls []string
}

func (s *stubDeleteCustomer) Execute(_ context.Context, id string) error {
	s.calls = append(s.calls, id)
	return s.err
}

type stubListCustomerWhatsAppMessages struct {
	out []whatsappDomain.Message
	err error
	got string
}

func (s *stubListCustomerWhatsAppMessages) Execute(_ context.Context, customerID string) ([]whatsappDomain.Message, error) {
	s.got = customerID
	return s.out, s.err
}

func newTestRouter(list *stubListCustomers, create *stubCreateCustomer, update *stubUpdateCustomer, del *stubDeleteCustomer) *gin.Engine {
	h := customerhandler.NewHandler(list, create, update, del, &stubListCustomerWhatsAppMessages{}, &stubGetCustomer{})
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

func doRequest(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestListCustomers_success(t *testing.T) {
	list := &stubListCustomers{out: []customersDomain.Customer{{ID: "c1", Email: "a@b.com"}}}
	w := doRequest(newTestRouter(list, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{}), "GET", "/api/v1/customers", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "a@b.com")
}

func TestCreateCustomer_success(t *testing.T) {
	create := &stubCreateCustomer{}
	body := gencustomers.CreateCustomerRequest{Email: ptr("jane@example.com")}
	w := doRequest(newTestRouter(&stubListCustomers{}, create, &stubUpdateCustomer{}, &stubDeleteCustomer{}), "POST", "/api/v1/customers", body)

	require.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, "jane@example.com", create.gotInput.Email)
}

func TestCreateCustomer_withoutEmail(t *testing.T) {
	create := &stubCreateCustomer{}
	first := "Ana"
	w := doRequest(newTestRouter(&stubListCustomers{}, create, &stubUpdateCustomer{}, &stubDeleteCustomer{}), "POST", "/api/v1/customers", gencustomers.CreateCustomerRequest{FirstName: &first})

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "Ana", create.gotInput.FirstName)
}

func TestCreateCustomer_unidentifiedIs422(t *testing.T) {
	create := &stubCreateCustomer{err: customersDomain.ErrCustomerUnidentified}
	w := doRequest(newTestRouter(&stubListCustomers{}, create, &stubUpdateCustomer{}, &stubDeleteCustomer{}), "POST", "/api/v1/customers", gencustomers.CreateCustomerRequest{})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "CUSTOMER_UNIDENTIFIED")
}

func TestCreateCustomer_roundTripsBillingAddress(t *testing.T) {
	create := &stubCreateCustomer{}
	addr1 := "123 Main St"
	body := gencustomers.CreateCustomerRequest{Email: ptr("jane@example.com"), Billing: &gencustomers.Address{Address1: &addr1}}
	doRequest(newTestRouter(&stubListCustomers{}, create, &stubUpdateCustomer{}, &stubDeleteCustomer{}), "POST", "/api/v1/customers", body)

	assert.Equal(t, "123 Main St", create.gotInput.Billing.Address1)
}

func TestUpdateCustomer_success(t *testing.T) {
	update := &stubUpdateCustomer{}
	body := gencustomers.UpdateCustomerRequest{Email: ptr("new@example.com")}
	w := doRequest(newTestRouter(&stubListCustomers{}, &stubCreateCustomer{}, update, &stubDeleteCustomer{}), "PATCH", "/api/v1/customers/c1", body)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "c1", update.gotInput.ID)
	assert.Equal(t, patch.Of("new@example.com"), update.gotInput.Email)
}

// Only the properties the body names are changed; null unlinks the shop id.
func TestUpdateCustomer_leftOutKeepsNullClears(t *testing.T) {
	update := &stubUpdateCustomer{}
	body := map[string]any{"customer_note": "front door", "woo_customer_id": nil}
	w := doRequest(newTestRouter(&stubListCustomers{}, &stubCreateCustomer{}, update, &stubDeleteCustomer{}), "PATCH", "/api/v1/customers/c1", body)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	in := update.gotInput
	assert.Equal(t, patch.Of("front door"), in.CustomerNote)
	assert.True(t, in.WooCustomerID.Set)
	assert.Nil(t, in.WooCustomerID.Value)
	for name, set := range map[string]bool{
		"email": in.Email.Set, "first_name": in.FirstName.Set, "last_name": in.LastName.Set, "username": in.Username.Set,
		"role": in.Role.Set, "billing": in.Billing.Set, "avatar_url": in.AvatarURL.Set,
	} {
		assert.False(t, set, name)
	}
	assert.Nil(t, in.Type)
	assert.Nil(t, in.CompanyName)
	assert.Nil(t, in.Shipping)
	assert.Nil(t, in.ShipToBilling)
	assert.Nil(t, in.Invoicing)
}

func TestUpdateCustomer_notFound(t *testing.T) {
	update := &stubUpdateCustomer{err: customersDomain.ErrCustomerNotFound}
	body := gencustomers.UpdateCustomerRequest{Email: ptr("new@example.com")}
	w := doRequest(newTestRouter(&stubListCustomers{}, &stubCreateCustomer{}, update, &stubDeleteCustomer{}), "PATCH", "/api/v1/customers/missing", body)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestDeleteCustomer_success(t *testing.T) {
	del := &stubDeleteCustomer{}
	w := doRequest(newTestRouter(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, del), "DELETE", "/api/v1/customers/c1", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{"c1"}, del.calls)
}

func TestDeleteCustomer_notFound(t *testing.T) {
	del := &stubDeleteCustomer{err: customersDomain.ErrCustomerNotFound}
	w := doRequest(newTestRouter(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, del), "DELETE", "/api/v1/customers/missing", nil)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestListCustomerWhatsAppMessages_success(t *testing.T) {
	custID := "cust-1"
	list := &stubListCustomerWhatsAppMessages{out: []whatsappDomain.Message{
		{ID: "msg-1", PhoneE164: "31612345678", CustomerID: &custID, Direction: whatsappDomain.MessageDirectionInbound, Body: "STOCK ABC123"},
	}}
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{}, list, &stubGetCustomer{})
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)

	w := doRequest(r, "GET", "/api/v1/customers/cust-1/whatsapp-messages", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "cust-1", list.got)
	assert.Contains(t, w.Body.String(), "STOCK ABC123")
}

type stubGetCustomer struct {
	out *customersDomain.Customer
	err error
}

func (s *stubGetCustomer) Execute(_ context.Context, _ string) (*customersDomain.Customer, error) {
	return s.out, s.err
}

func TestGetCustomer_returnsTheCustomerWithAddresses(t *testing.T) {
	get := &stubGetCustomer{out: &customersDomain.Customer{ID: "cust-1", Email: "ana@sabor.nl", FirstName: "Ana",
		Billing: customersDomain.Address{City: "Utrecht"}}}
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{}, &stubListCustomerWhatsAppMessages{}, get)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)

	w := doRequest(r, "GET", "/api/v1/customers/cust-1", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"city":"Utrecht"`)
}

func TestGetCustomer_notFound(t *testing.T) {
	get := &stubGetCustomer{err: customersDomain.ErrCustomerNotFound}
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{}, &stubListCustomerWhatsAppMessages{}, get)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)

	assert.Equal(t, http.StatusNotFound, doRequest(r, "GET", "/api/v1/customers/missing", nil).Code)
}

// A malformed id is a customer that is not there: the repository answers
// not found before Postgres can refuse the id as a uuid.
func TestGetCustomer_malformedIDIsNotFound(t *testing.T) {
	get := &stubGetCustomer{err: fmt.Errorf("getCustomer: %w", customersDomain.ErrCustomerNotFound)}
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{}, &stubListCustomerWhatsAppMessages{}, get)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)

	w := doRequest(r, "GET", "/api/v1/customers/c1", nil)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "CUSTOMER_NOT_FOUND")
}

func ptr(s string) *string { return &s }

func TestUpdateCustomer_shipToBillingAndShippingPassThrough(t *testing.T) {
	update := &stubUpdateCustomer{}
	r := newTestRouter(&stubListCustomers{}, &stubCreateCustomer{}, update, &stubDeleteCustomer{})

	w := doRequest(r, "PATCH", "/api/v1/customers/c1", map[string]any{"email": "a@x.nl", "ship_to_billing": true})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, update.gotInput.ShipToBilling)
	assert.True(t, *update.gotInput.ShipToBilling)
	assert.Nil(t, update.gotInput.Shipping, "left out: the addresses stay as they are")

	w = doRequest(r, "PATCH", "/api/v1/customers/c1", map[string]any{"email": "a@x.nl", "shipping": map[string]any{"address_1": "Dock 2"}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, update.gotInput.ShipToBilling)
	require.NotNil(t, update.gotInput.Shipping)
	assert.Equal(t, "Dock 2", update.gotInput.Shipping.Address1)
}

func TestGetCustomer_showsShipToBilling(t *testing.T) {
	get := &stubGetCustomer{out: &customersDomain.Customer{ID: "c1", Email: "a@x.nl", ShipToBilling: true}}
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{}, &stubListCustomerWhatsAppMessages{}, get)
	r := gin.New()
	gencustomers.RegisterHandlers(r.Group("/api/v1"), h)

	w := doRequest(r, "GET", "/api/v1/customers/c1", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"ship_to_billing":true`)
}
