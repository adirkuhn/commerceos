package customers_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	customerhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/customers"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubEmailChanges struct {
	err                     error
	email, reason, changeID string
}

func (s *stubEmailChanges) change(status customersDomain.EmailChangeStatus) *customersDomain.EmailChange {
	return &customersDomain.EmailChange{ID: "ec-1", CustomerID: candidateID, OldEmail: "ana@old.example", NewEmail: "ana@new.example",
		Status: status, ExpiresAt: phoneAt, CreatedAt: phoneAt}
}

func (s *stubEmailChanges) Execute(_ context.Context, _, email, _ string) (*customersDomain.EmailChange, error) {
	s.email = email
	if s.err != nil {
		return nil, s.err
	}
	return s.change(customersDomain.EmailChangePending), nil
}

func (s *stubEmailChanges) Approve(_ context.Context, _, changeID, _ string) (*customersDomain.EmailChange, error) {
	s.changeID = changeID
	if s.err != nil {
		return nil, s.err
	}
	return s.change(customersDomain.EmailChangeApproved), nil
}

func (s *stubEmailChanges) Refuse(_ context.Context, _, changeID, reason, _ string) (*customersDomain.EmailChange, error) {
	s.changeID, s.reason = changeID, reason
	if s.err != nil {
		return nil, s.err
	}
	return s.change(customersDomain.EmailChangeRefused), nil
}

func (s *stubEmailChanges) List(context.Context, string) ([]customersDomain.EmailChange, error) {
	if s.err != nil {
		return nil, s.err
	}
	return []customersDomain.EmailChange{*s.change(customersDomain.EmailChangeConfirmed)}, nil
}

func (s *stubEmailChanges) ByID(context.Context, string) (*customersDomain.EmailChange, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.change(customersDomain.EmailChangePending), nil
}

func (s *stubEmailChanges) Get(context.Context, string, string) (*customersDomain.EmailChange, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.change(customersDomain.EmailChangeConfirmed), nil
}

func emailRouter(s *stubEmailChanges) *gin.Engine {
	h := customerhandler.NewHandler(&stubListCustomers{}, &stubCreateCustomer{}, &stubUpdateCustomer{}, &stubDeleteCustomer{},
		&stubListCustomerWhatsAppMessages{}, &stubGetCustomer{}).WithEmailChanges(s, s, s)
	spec, err := gencustomers.GetSpec()
	if err != nil {
		panic(err)
	}
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.OpenAPIValidator(spec))
	gencustomers.RegisterHandlers(g, h)
	return r
}

// #344: staff ask for, read, approve and refuse email changes.
func TestCustomerEmailChangeRoutes(t *testing.T) {
	s := &stubEmailChanges{}
	base := "/api/v1/customers/" + candidateID + "/email-changes"
	w := doRequest(emailRouter(s), http.MethodPost, base, map[string]any{"email": "ana@new.example"})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "ana@new.example", s.email)
	assert.Contains(t, w.Body.String(), `"status":"pending"`)
	assert.Contains(t, w.Body.String(), `"old_email":"ana@old.example"`)

	w = doRequest(emailRouter(s), http.MethodGet, base, nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"status":"confirmed"`)
	w = doRequest(emailRouter(s), http.MethodGet, base+"/ec-1", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = doRequest(emailRouter(s), http.MethodGet, "/api/v1/email-changes/ec-1", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"customer_id":"`+candidateID+`"`)
	assert.Equal(t, http.StatusNotFound, doRequest(emailRouter(&stubEmailChanges{err: customersDomain.ErrEmailChangeNotFound}), http.MethodGet, "/api/v1/email-changes/x", nil).Code)

	w = doRequest(emailRouter(s), http.MethodPost, base+"/ec-1/approve", nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "ec-1", s.changeID)
	assert.Contains(t, w.Body.String(), `"status":"approved"`)

	w = doRequest(emailRouter(s), http.MethodPost, base+"/ec-1/refuse", map[string]any{"reason": "not her"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "not her", s.reason)
}

func TestCustomerEmailChangeRoutes_errors(t *testing.T) {
	base := "/api/v1/customers/" + candidateID + "/email-changes"
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{customersDomain.ErrInvalidEmail, http.StatusUnprocessableEntity, "CUSTOMER_INVALID_EMAIL"},
		{customersDomain.ErrEmailUnchanged, http.StatusUnprocessableEntity, "CUSTOMER_EMAIL_UNCHANGED"},
		{customersDomain.ErrCustomerNotFound, http.StatusNotFound, ""},
	} {
		w := doRequest(emailRouter(&stubEmailChanges{err: c.err}), http.MethodPost, base, map[string]any{"email": "x@y.example"})
		assert.Equal(t, c.status, w.Code, c.err.Error())
		if c.code != "" {
			assert.Equal(t, c.code, errorCode(t, w.Body.Bytes()))
		}
	}
	for _, c := range []struct {
		err    error
		status int
	}{
		{customersDomain.ErrEmailChangeNotConfirmed, http.StatusConflict},
		{customersDomain.ErrEmailChangeClosed, http.StatusConflict},
		{customersDomain.ErrEmailChangeNotFound, http.StatusNotFound},
	} {
		w := doRequest(emailRouter(&stubEmailChanges{err: c.err}), http.MethodPost, base+"/ec-1/approve", nil)
		assert.Equal(t, c.status, w.Code, c.err.Error())
	}
	w := doRequest(emailRouter(&stubEmailChanges{}), http.MethodPost, base, map[string]any{})
	assert.Equal(t, http.StatusBadRequest, w.Code, "email is required (the contract)")
}
