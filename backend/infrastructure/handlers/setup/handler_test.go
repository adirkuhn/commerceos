package setup_test

import (
	"bytes"
	"context"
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

	gensetup "github.com/adirkuhn/commerceos/api/setup"
	"github.com/adirkuhn/commerceos/domain/setup"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/setup"
)

func init() { gin.SetMode(gin.TestMode) }

var stamp = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

type stub struct {
	calls []string
	err   error
	out   setup.Checklist
}

func (s *stub) Get(context.Context) (setup.Checklist, error) {
	s.calls = append(s.calls, "get")
	return s.out, s.err
}
func (s *stub) Dismiss(context.Context) (setup.Checklist, error) {
	s.calls = append(s.calls, "dismiss")
	return s.out, s.err
}
func (s *stub) Restore(context.Context) (setup.Checklist, error) {
	s.calls = append(s.calls, "restore")
	return s.out, s.err
}
func (s *stub) KeepModules(context.Context) (setup.Checklist, error) {
	s.calls = append(s.calls, "keep")
	return s.out, s.err
}

// serve runs one request and checks the response against the contract.
func serve(t *testing.T, s *stub, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := gensetup.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	gensetup.RegisterHandlers(g, handler.NewHandler(s))
	req := httptest.NewRequest(method, path, http.NoBody)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	spec.Servers = nil
	router, err := gorillamux.NewRouter(spec)
	require.NoError(t, err)
	check := httptest.NewRequest(method, path[len("/api/v1"):], bytes.NewBuffer(nil))
	route, params, err := router.FindRoute(check)
	require.NoError(t, err)
	in := &openapi3filter.RequestValidationInput{Request: check, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
	out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: w.Code, Header: w.Header(),
		Options: &openapi3filter.Options{IncludeResponseStatus: true}}
	out.SetBodyBytes(w.Body.Bytes())
	require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response follows the contract: %s", w.Body.String())
	return w
}

func checklist() setup.Checklist {
	return setup.Checklist{
		Items: []setup.Item{
			{Step: setup.StepCompany, Status: setup.Todo, Missing: []string{"address", "kvk_number"}},
			{Step: setup.StepTimezone, Status: setup.Done, Missing: []string{}},
			{Step: setup.StepEmail, Status: setup.Attention, Missing: []string{}},
			{Step: setup.StepLayout, Status: setup.Done, Missing: []string{"logo"}},
		},
		Done: 2, Total: 4,
	}
}

func TestGet(t *testing.T) {
	w := serve(t, &stub{out: checklist()}, http.MethodGet, "/api/v1/setup-checklist")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"items":[
		{"step":"company","status":"todo","missing":["address","kvk_number"]},
		{"step":"timezone","status":"done","missing":[]},
		{"step":"email","status":"attention","missing":[]},
		{"step":"layout","status":"done","missing":["logo"]}],
		"done":2,"total":4,"complete":false,"dismissed_at":null}}`, w.Body.String())
}

func TestDismissRestoreKeep(t *testing.T) {
	c := checklist()
	c.DismissedAt = &stamp
	s := &stub{out: c}
	w := serve(t, s, http.MethodPut, "/api/v1/setup-checklist/dismissal")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"dismissed_at":"2026-12-05T09:00:00Z"`)
	require.Equal(t, http.StatusOK, serve(t, s, http.MethodDelete, "/api/v1/setup-checklist/dismissal").Code)
	require.Equal(t, http.StatusOK, serve(t, s, http.MethodPost, "/api/v1/setup-checklist/modules-kept").Code)
	assert.Equal(t, []string{"dismiss", "restore", "keep"}, s.calls)
}

func TestAdminOnly(t *testing.T) {
	w := serve(t, &stub{err: setup.ErrAdminOnly}, http.MethodGet, "/api/v1/setup-checklist")
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), `"SETUP_CHECKLIST_ADMIN_ONLY"`)
}
