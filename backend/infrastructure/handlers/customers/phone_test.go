package customers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

var phoneAt = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

type stubPhones struct {
	err                       error
	phone, verification, code string
}

func (s *stubPhones) send() *sendStub       { return &sendStub{s} }
func (s *stubPhones) confirm() *confirmStub { return &confirmStub{s} }
func (s *stubPhones) stop() *stopStub       { return &stopStub{s} }
func (s *stubPhones) link() *linkStub       { return &linkStub{s} }

type sendStub struct{ s *stubPhones }

func (x *sendStub) Execute(_ context.Context, id, phone string) (*customersDomain.PhoneVerification, error) {
	x.s.phone = phone
	if x.s.err != nil {
		return nil, x.s.err
	}
	return &customersDomain.PhoneVerification{ID: "v-1", CustomerID: id, PhoneE164: "31612345678", ExpiresAt: phoneAt}, nil
}

type confirmStub struct{ s *stubPhones }

func (x *confirmStub) Execute(_ context.Context, id, verification, code, _ string) (*customersDomain.Customer, error) {
	x.s.verification, x.s.code = verification, code
	if x.s.err != nil {
		return nil, x.s.err
	}
	return &customersDomain.Customer{ID: id, PhoneE164: "31612345678", PhoneConfirmedAt: &phoneAt}, nil
}

type stopStub struct{ s *stubPhones }

func (x *stopStub) Execute(_ context.Context, id, _ string) (*customersDomain.Customer, error) {
	if x.s.err != nil {
		return nil, x.s.err
	}
	return &customersDomain.Customer{ID: id, PhoneE164: "31612345678", TrackingChannel: customersDomain.TrackingEmail}, nil
}

type linkStub struct{ s *stubPhones }

func (x *linkStub) Execute(_ context.Context, _ string) (*appcustomers.PhoneLink, error) {
	if x.s.err != nil {
		return nil, x.s.err
	}
	return &appcustomers.PhoneLink{VerificationID: "v-2", URL: "https://wa.me/31201234567?text=CONFIRM-ABCDEFGH", Text: "CONFIRM-ABCDEFGH", ExpiresAt: phoneAt}, nil
}

func phoneRouter(s *stubPhones) *gin.Engine {
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{},
		&stubListCustomerWhatsAppMessages{}, &stubGetCustomer{}).WithPhones(s.send(), s.confirm(), s.stop(), s.link())
	spec, err := gencustomers.GetSpec()
	if err != nil {
		panic(err)
	}
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.OpenAPIValidator(spec)) // as cmd/api serves it
	gencustomers.RegisterHandlers(g, h)
	return r
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var out struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	return out.Error.Code
}

// #344: staff confirm a customer's WhatsApp number with a code, or a link.
func TestCustomerPhoneRoutes(t *testing.T) {
	s := &stubPhones{}
	base := "/api/v1/customers/" + candidateID
	w := doRequest(phoneRouter(s), http.MethodPost, base+"/whatsapp-verifications", map[string]any{"phone": "+31 6 12345678"})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "+31 6 12345678", s.phone)
	assert.Contains(t, w.Body.String(), `"phone":"31612345678"`)

	w = doRequest(phoneRouter(s), http.MethodPost, base+"/whatsapp-verifications/v-1/confirm", map[string]any{"code": "123456"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]string{"v-1", "123456"}, [2]string{s.verification, s.code})
	assert.Contains(t, w.Body.String(), `"whatsapp_confirmed":true`)

	w = doRequest(phoneRouter(s), http.MethodPost, base+"/whatsapp-links", nil)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"url":"https://wa.me/31201234567?text=CONFIRM-ABCDEFGH"`)

	w = doRequest(phoneRouter(s), http.MethodPost, base+"/whatsapp/stop", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"whatsapp_confirmed":false`)
}

func TestCustomerPhoneRoutes_errors(t *testing.T) {
	base := "/api/v1/customers/" + candidateID
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{customersDomain.ErrInvalidPhone, http.StatusUnprocessableEntity, "CUSTOMER_INVALID_PHONE"},
		{customersDomain.ErrPhoneInUse, http.StatusConflict, "CUSTOMER_PHONE_IN_USE"},
		{customersDomain.ErrWhatsAppNotConnected, http.StatusConflict, "CUSTOMER_WHATSAPP_NOT_CONNECTED"},
		{customersDomain.ErrPhoneCodeRateLimited, http.StatusTooManyRequests, "CUSTOMER_PHONE_CODE_RATE_LIMITED"},
		{customersDomain.ErrCustomerNotFound, http.StatusNotFound, ""},
	} {
		w := doRequest(phoneRouter(&stubPhones{err: c.err}), http.MethodPost, base+"/whatsapp-verifications", map[string]any{"phone": "+31612345678"})
		assert.Equal(t, c.status, w.Code, c.err.Error())
		if c.code != "" {
			assert.Equal(t, c.code, errorCode(t, w.Body.Bytes()))
		}
	}
	for _, c := range []struct {
		err    error
		status int
	}{
		{customersDomain.ErrPhoneCodeWrong, http.StatusUnprocessableEntity},
		{customersDomain.ErrPhoneCodeExpired, http.StatusUnprocessableEntity},
		{customersDomain.ErrPhoneCodeTooManyAttempts, http.StatusUnprocessableEntity},
		{customersDomain.ErrPhoneVerificationNotFound, http.StatusNotFound},
	} {
		w := doRequest(phoneRouter(&stubPhones{err: c.err}), http.MethodPost, base+"/whatsapp-verifications/v-1/confirm", map[string]any{"code": "123456"})
		assert.Equal(t, c.status, w.Code, c.err.Error())
	}
	w := doRequest(phoneRouter(&stubPhones{}), http.MethodPost, base+"/whatsapp-verifications/v-1/confirm", map[string]any{"code": "12"})
	assert.Equal(t, http.StatusBadRequest, w.Code, "a code is 6 digits (the contract)")
	w = doRequest(phoneRouter(&stubPhones{}), http.MethodPost, base+"/whatsapp-verifications", map[string]any{})
	assert.Equal(t, http.StatusBadRequest, w.Code, "phone is required (the contract)")
	w = doRequest(phoneRouter(&stubPhones{err: customersDomain.ErrWhatsAppShopNumberMissing}), http.MethodPost, base+"/whatsapp-links", nil)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, "CUSTOMER_WHATSAPP_SHOP_NUMBER_MISSING", errorCode(t, w.Body.Bytes()))
}
