package senders_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gensenders "github.com/adirkuhn/commerceos/api/senders"
	"github.com/adirkuhn/commerceos/domain/senders"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/senders"
)

func init() { gin.SetMode(gin.TestMode) }

var stamp = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

const id = "8f8a4f2e-3c55-4a5e-9d6b-2a1f4b7c9e01"

type stub struct {
	gotID string
	gotIn senders.Input
	calls []string
	out   *senders.Identity
	err   error
}

func (s *stub) List(context.Context) ([]senders.Identity, error) {
	s.calls = append(s.calls, "list")
	if s.out == nil {
		return []senders.Identity{}, s.err
	}
	return []senders.Identity{*s.out}, s.err
}
func (s *stub) Get(_ context.Context, id string) (*senders.Identity, error) {
	s.calls, s.gotID = append(s.calls, "get"), id
	return s.out, s.err
}
func (s *stub) Create(_ context.Context, in senders.Input) (*senders.Identity, error) {
	s.calls, s.gotIn = append(s.calls, "create"), in
	return s.out, s.err
}
func (s *stub) Update(_ context.Context, id string, in senders.Input) (*senders.Identity, error) {
	s.calls, s.gotID, s.gotIn = append(s.calls, "update"), id, in
	return s.out, s.err
}
func (s *stub) Archive(_ context.Context, id string) (*senders.Identity, error) {
	s.calls, s.gotID = append(s.calls, "archive"), id
	return s.out, s.err
}
func (s *stub) Restore(_ context.Context, id string) (*senders.Identity, error) {
	s.calls, s.gotID = append(s.calls, "restore"), id
	return s.out, s.err
}

// serve runs one request and checks the response against the contract.
func serve(t *testing.T, s *stub, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := gensenders.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	gensenders.RegisterHandlers(g, handler.NewHandler(s))
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code < 300 {
		spec.Servers = nil
		router, err := gorillamux.NewRouter(spec)
		require.NoError(t, err)
		check := httptest.NewRequest(method, path[len("/api/v1"):], bytes.NewBufferString(body))
		check.Header.Set("Content-Type", "application/json")
		route, params, err := router.FindRoute(check)
		require.NoError(t, err)
		in := &openapi3filter.RequestValidationInput{Request: check, PathParams: params, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
		out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: w.Code, Header: w.Header(),
			Options: &openapi3filter.Options{IncludeResponseStatus: true}}
		out.SetBodyBytes(w.Body.Bytes())
		require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response follows the contract")
	}
	return w
}

var png = []byte("\x89PNG\r\n\x1a\nimage")

func outlet() *senders.Identity {
	return &senders.Identity{ID: id, TenantID: "t-1", Input: senders.Input{TradingName: "Example Outlet", Email: "outlet@example.com",
		Address: senders.Address{City: "Utrecht", Country: "NL"}, IBAN: "NL91ABNA0417164300", Logo: &senders.Logo{ContentType: "image/png", Data: png}},
		CreatedAt: stamp, UpdatedAt: stamp}
}

func TestCreateSenderIdentity(t *testing.T) {
	s := &stub{out: outlet()}
	logo := base64.StdEncoding.EncodeToString(png)

	w := serve(t, s, http.MethodPost, "/api/v1/sender-identities", `{"trading_name":"Example Outlet","email":"outlet@example.com",
		"address":{"city":"Utrecht","country":"NL"},"iban":"NL91ABNA0417164300","legal_name":"","vat_number":"","chamber_of_commerce":"","reply_to":"","phone":"","website":"","bic":"","bank_account_name":"","logo":{"content_type":"image/png","data":"`+logo+`"}}`)

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, senders.Input{TradingName: "Example Outlet", Email: "outlet@example.com", Address: senders.Address{City: "Utrecht", Country: "NL"},
		IBAN: "NL91ABNA0417164300", Logo: &senders.Logo{ContentType: "image/png", Data: png}}, s.gotIn)
	assert.JSONEq(t, `{"data":{"id":"`+id+`","trading_name":"Example Outlet","legal_name":"","vat_number":"","chamber_of_commerce":"",
		"address":{"street":"","house_number":"","postal_code":"","city":"Utrecht","country":"NL"},"email":"outlet@example.com","reply_to":"",
		"phone":"","website":"","iban":"NL91ABNA0417164300","bic":"","bank_account_name":"","logo":{"content_type":"image/png","data":"`+logo+`"},
		"archived_at":null,"created_at":"2026-12-05T09:00:00Z","updated_at":"2026-12-05T09:00:00Z"}}`, w.Body.String())
}

func TestListAndGet(t *testing.T) {
	s := &stub{out: outlet()}

	w := serve(t, s, http.MethodGet, "/api/v1/sender-identities", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "Example Outlet")

	w = serve(t, s, http.MethodGet, "/api/v1/sender-identities/"+id, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, id, s.gotID)

	empty := serve(t, &stub{}, http.MethodGet, "/api/v1/sender-identities", "")
	assert.JSONEq(t, `{"data":[]}`, empty.Body.String())
}

func TestUpdateArchiveRestore(t *testing.T) {
	s := &stub{out: outlet()}

	w := serve(t, s, http.MethodPut, "/api/v1/sender-identities/"+id, `{"trading_name":"Example Market","logo":null,"email":"","address":{},"iban":"","legal_name":"","vat_number":"","chamber_of_commerce":"","reply_to":"","phone":"","website":"","bic":"","bank_account_name":""}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, senders.Input{TradingName: "Example Market"}, s.gotIn)

	archived := outlet()
	archived.ArchivedAt = &stamp
	s.out = archived
	w = serve(t, s, http.MethodPost, "/api/v1/sender-identities/"+id+"/archive", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"archived_at":"2026-12-05T09:00:00Z"`)

	s.out = outlet()
	w = serve(t, s, http.MethodPost, "/api/v1/sender-identities/"+id+"/restore", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"update", "archive", "restore"}, s.calls)
}

func TestErrors(t *testing.T) {
	cases := map[error]struct {
		code int
		want string
	}{
		senders.ErrNotFound:     {http.StatusNotFound, "SENDER_IDENTITY_NOT_FOUND"},
		senders.ErrNameTaken:    {http.StatusConflict, "SENDER_IDENTITY_NAME_TAKEN"},
		senders.ErrInvalidIBAN:  {http.StatusUnprocessableEntity, "SENDER_IDENTITY_INVALID_IBAN"},
		senders.ErrInvalidLogo:  {http.StatusUnprocessableEntity, "SENDER_IDENTITY_INVALID_LOGO"},
		senders.ErrLogoTooLarge: {http.StatusUnprocessableEntity, "SENDER_IDENTITY_LOGO_TOO_LARGE"},
		assert.AnError:          {http.StatusInternalServerError, "INTERNAL"},
	}
	for err, c := range cases {
		w := serve(t, &stub{err: err}, http.MethodPut, "/api/v1/sender-identities/"+id, `{"trading_name":"Example Outlet","logo":null,"email":"","address":{},"iban":"","legal_name":"","vat_number":"","chamber_of_commerce":"","reply_to":"","phone":"","website":"","bic":"","bank_account_name":""}`)
		assert.Equal(t, c.code, w.Code, err.Error())
		assert.Contains(t, w.Body.String(), c.want)
	}
}

func TestRequestContract(t *testing.T) {
	s := &stub{out: outlet()}
	assert.Equal(t, http.StatusBadRequest, serve(t, s, http.MethodPost, "/api/v1/sender-identities", `{}`).Code, "a trading name is required")
	assert.Equal(t, http.StatusBadRequest, serve(t, s, http.MethodPost, "/api/v1/sender-identities",
		`{"trading_name":"Example Outlet","logo":{"content_type":"image/gif","data":"R0lG"}}`).Code)
	assert.Equal(t, http.StatusBadRequest, serve(t, s, http.MethodGet, "/api/v1/sender-identities/not-a-uuid", "").Code)
	assert.Empty(t, s.calls)
}
