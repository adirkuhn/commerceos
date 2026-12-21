package lookups_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genlookups "github.com/adirkuhn/commerceos/api/lookups"
	applookups "github.com/adirkuhn/commerceos/application/lookups"
	"github.com/adirkuhn/commerceos/domain/lookups"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/lookups"
)

func init() { gin.SetMode(gin.TestMode) }

var stamp = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

type stub struct {
	calls []string
	args  []string
	err   error
	view  *applookups.SettingsView
}

func (s *stub) call(name string, args ...string) {
	s.calls = append(s.calls, name)
	s.args = append(s.args, args...)
}

func (s *stub) Availability(context.Context) (applookups.Availability, error) {
	s.call("availability")
	return applookups.Availability{VIES: true}, s.err
}
func (s *stub) Settings(context.Context) (*applookups.SettingsView, error) {
	s.call("settings")
	return s.view, s.err
}
func (s *stub) UpdateSettings(_ context.Context, v, k bool, env lookups.KVKEnvironment) (*applookups.SettingsView, error) {
	s.call("update", string(env))
	return s.view, s.err
}
func (s *stub) SetKVKKey(_ context.Context, key string) (*applookups.SettingsView, error) {
	s.call("setKey", key)
	return s.view, s.err
}
func (s *stub) RemoveKVKKey(context.Context) (*applookups.SettingsView, error) {
	s.call("removeKey")
	return s.view, s.err
}
func (s *stub) TestKVK(context.Context) error {
	s.call("test")
	return s.err
}
func (s *stub) SetKVKWebsite(_ context.Context, on bool) (*applookups.SettingsView, error) {
	if on {
		s.call("website", "on")
	} else {
		s.call("website", "off")
	}
	return s.view, s.err
}
func (s *stub) CheckKVKWebsite(context.Context) error {
	s.call("checkWebsite")
	return s.err
}
func (s *stub) CheckVAT(_ context.Context, n string) (*applookups.VATCheckResult, error) {
	s.call("check", n)
	return &lookups.VATCheck{VATNumber: "NL123456782B01", Valid: true, Name: "EXAMPLE SHOP B.V.", CheckedAt: stamp}, s.err
}
func (s *stub) VATCheck(_ context.Context, n string) (*applookups.VATCheckResult, error) {
	s.call("getCheck", n)
	return &lookups.VATCheck{VATNumber: "NL123456782B01", Valid: false, CheckedAt: stamp}, s.err
}
func (s *stub) SearchKVK(_ context.Context, q string) ([]lookups.KVKResult, error) {
	s.call("search", q)
	return []lookups.KVKResult{{KVKNumber: "12345678", EstablishmentNumber: "000012345678", Name: "Example Shop B.V.", City: "Amsterdam", Main: true}}, s.err
}
func (s *stub) KVKProfile(_ context.Context, n, est string) (*lookups.KVKProfile, error) {
	s.call("profile", n, est)
	return &lookups.KVKProfile{KVKNumber: n, EstablishmentNumber: "000012345678", Name: "Example Shop B.V.", LegalForm: "B.V.",
		Address: lookups.KVKAddress{Street: "Voorbeeldstraat", HouseNumber: "1", HouseLetter: "a", PostalCode: "1234 AB", City: "Amsterdam", Country: "NL"}}, s.err
}

// serve runs one request and checks a successful response against the
// contract.
func serve(t *testing.T, s *stub, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := genlookups.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genlookups.RegisterHandlers(g, handler.NewHandler(s))
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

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
	require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response follows the contract: %s", w.Body.String())
	return w
}

func view() *applookups.SettingsView {
	return &applookups.SettingsView{VIESEnabled: true, KVKEnabled: true, KVKEnvironment: lookups.KVKTest, KVKReady: true,
		KVKKeySetAt: &stamp, KVKKeyFingerprint: "aa:bb:cc:dd:ee:ff:00:11"}
}

func TestAvailability(t *testing.T) {
	w := serve(t, &stub{}, http.MethodGet, "/api/v1/lookups", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"vies":true,"kvk":false,"kvk_source":""}}`, w.Body.String())
}

func TestSettings_RoundTrip(t *testing.T) {
	s := &stub{view: view()}
	w := serve(t, s, http.MethodGet, "/api/v1/lookup-settings", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"kvk_key_fingerprint":"aa:bb:cc:dd:ee:ff:00:11"`)

	w = serve(t, s, http.MethodPut, "/api/v1/lookup-settings", `{"vies_enabled":true,"kvk_enabled":true,"kvk_environment":"test"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = serve(t, s, http.MethodPut, "/api/v1/lookup-settings/kvk-key", `{"api_key":"l7xxexample"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "l7xxexample", "the key never comes back")

	w = serve(t, s, http.MethodDelete, "/api/v1/lookup-settings/kvk-key", "")
	require.Equal(t, http.StatusOK, w.Code)

	w = serve(t, s, http.MethodPost, "/api/v1/lookup-settings/kvk-key/test", "")
	require.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, []string{"settings", "update", "setKey", "removeKey", "test"}, s.calls)
}

func TestSettings_Errors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{lookups.ErrForbidden, http.StatusForbidden, "LOOKUP_SETTINGS_ADMIN_ONLY"},
		{lookups.ErrKVKNotSetUp, http.StatusConflict, "KVK_NOT_SET_UP"},
		{lookups.ErrKVKKeyRejected, http.StatusConflict, "KVK_KEY_REJECTED"},
		{lookups.ErrKVKUnavailable, http.StatusServiceUnavailable, "KVK_UNAVAILABLE"},
	} {
		w := serve(t, &stub{err: tc.err}, http.MethodPost, "/api/v1/lookup-settings/kvk-key/test", "")
		assert.Equal(t, tc.status, w.Code, tc.code)
		assert.Contains(t, w.Body.String(), tc.code)
	}
	w := serve(t, &stub{err: lookups.ErrKVKKeyInvalid}, http.MethodPut, "/api/v1/lookup-settings/kvk-key", `{"api_key":"bad key"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "KVK_INVALID_KEY")
}

func TestCheckVatNumber(t *testing.T) {
	s := &stub{}
	w := serve(t, s, http.MethodPost, "/api/v1/vat-checks", `{"vat_number":"nl123456782b01"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"valid":true`)
	assert.Equal(t, []string{"nl123456782b01"}, s.args)

	w = serve(t, &stub{}, http.MethodGet, "/api/v1/vat-checks/NL123456782B01", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"valid":false`)

	for err, status := range map[error]int{
		lookups.ErrVIESOff:          http.StatusConflict,
		lookups.ErrVATNumberInvalid: http.StatusUnprocessableEntity,
		lookups.ErrVIESRateLimited:  http.StatusTooManyRequests,
		lookups.ErrVIESUnavailable:  http.StatusServiceUnavailable,
	} {
		w := serve(t, &stub{err: err}, http.MethodPost, "/api/v1/vat-checks", `{"vat_number":"DE123456789"}`)
		assert.Equal(t, status, w.Code, err.Error())
	}
	w = serve(t, &stub{err: lookups.ErrVATCheckNotFound}, http.MethodGet, "/api/v1/vat-checks/DE123456789", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestKVK(t *testing.T) {
	s := &stub{}
	w := serve(t, s, http.MethodGet, "/api/v1/kvk/search?q=Example+Shop", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"kvk_number":"12345678"`)

	w = serve(t, s, http.MethodGet, "/api/v1/kvk/profiles/12345678?establishment_number=000012345678", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"house_number":"1a"`)
	assert.Contains(t, w.Body.String(), `"trade_names":[]`)
	assert.Equal(t, []string{"Example Shop", "12345678", "000012345678"}, s.args)

	for err, status := range map[error]int{
		lookups.ErrKVKOff:          http.StatusConflict,
		lookups.ErrKVKQueryInvalid: http.StatusUnprocessableEntity,
		lookups.ErrKVKRateLimited:  http.StatusTooManyRequests,
		lookups.ErrKVKUnavailable:  http.StatusServiceUnavailable,
	} {
		w := serve(t, &stub{err: err}, http.MethodGet, "/api/v1/kvk/search?q=Example", "")
		assert.Equal(t, status, w.Code, err.Error())
	}
	w = serve(t, &stub{err: lookups.ErrKVKNotFound}, http.MethodGet, "/api/v1/kvk/profiles/12345678", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.True(t, strings.Contains(w.Body.String(), "KVK_NOT_FOUND"))
}

func TestKVKWebsite_Setting(t *testing.T) {
	v := view()
	v.KVKReady, v.KVKKeySetAt, v.KVKKeyFingerprint, v.KVKWebsiteEnabled, v.KVKSource = false, nil, "", true, lookups.KVKSourceWebsite
	s := &stub{view: v}
	w := serve(t, s, http.MethodPut, "/api/v1/lookup-settings/kvk-website", `{"enabled":true}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"kvk_website_enabled":true`)
	assert.Contains(t, w.Body.String(), `"kvk_source":"website"`)

	w = serve(t, s, http.MethodPut, "/api/v1/lookup-settings/kvk-website", `{"enabled":false}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"on", "off"}, s.args)

	w = serve(t, &stub{err: lookups.ErrForbidden}, http.MethodPut, "/api/v1/lookup-settings/kvk-website", `{"enabled":true}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestKVKWebsite_Check(t *testing.T) {
	s := &stub{}
	w := serve(t, s, http.MethodPost, "/api/v1/lookup-settings/kvk-website/check", "")
	require.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, []string{"checkWebsite"}, s.calls)

	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{lookups.ErrForbidden, http.StatusForbidden, "LOOKUP_SETTINGS_ADMIN_ONLY"},
		{lookups.ErrKVKBlocked, http.StatusServiceUnavailable, "KVK_BLOCKED"},
		{lookups.ErrKVKUnavailable, http.StatusServiceUnavailable, "KVK_UNAVAILABLE"},
		{lookups.ErrKVKRateLimited, http.StatusTooManyRequests, "KVK_RATE_LIMITED"},
	} {
		w := serve(t, &stub{err: tc.err}, http.MethodPost, "/api/v1/lookup-settings/kvk-website/check", "")
		assert.Equal(t, tc.status, w.Code, tc.code)
		assert.Contains(t, w.Body.String(), tc.code)
	}
}

func TestKVK_BlockedWebsiteSearch(t *testing.T) {
	w := serve(t, &stub{err: lookups.ErrKVKBlocked}, http.MethodGet, "/api/v1/kvk/search?q=Example", "")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "KVK_BLOCKED")
	w = serve(t, &stub{err: lookups.ErrKVKBlocked}, http.MethodGet, "/api/v1/kvk/profiles/12345678", "")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}
