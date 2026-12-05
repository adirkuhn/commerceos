package customfields_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

	gencf "github.com/adirkuhn/commerceos/api/customfields"
	cf "github.com/adirkuhn/commerceos/domain/customfields"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/customfields"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func init() { gin.SetMode(gin.TestMode) }

var stamp = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

const (
	defID = "8f8a4f2e-3c55-4a5e-9d6b-2a1f4b7c9e01"
	recID = "1b2c3d4e-5f60-4a7b-8c9d-0e1f2a3b4c5d"
)

type stub struct {
	calls  []string
	gotIn  cf.Input
	gotRaw map[string]string
	gotIDs []string
	out    *cf.Definition
	vals   []cf.Value
	err    error
}

func (s *stub) Definitions(context.Context, *cf.Entity) ([]cf.Definition, error) {
	s.calls = append(s.calls, "list")
	if s.out == nil {
		return []cf.Definition{}, s.err
	}
	return []cf.Definition{*s.out}, s.err
}
func (s *stub) Create(_ context.Context, in cf.Input) (*cf.Definition, error) {
	s.calls, s.gotIn = append(s.calls, "create"), in
	return s.out, s.err
}
func (s *stub) Update(_ context.Context, _ string, in cf.Input) (*cf.Definition, error) {
	s.calls, s.gotIn = append(s.calls, "update"), in
	return s.out, s.err
}
func (s *stub) Archive(context.Context, string) (*cf.Definition, error) {
	s.calls = append(s.calls, "archive")
	return s.out, s.err
}
func (s *stub) Restore(context.Context, string) (*cf.Definition, error) {
	s.calls = append(s.calls, "restore")
	return s.out, s.err
}
func (s *stub) Reorder(_ context.Context, _ cf.Entity, ids []string) ([]cf.Definition, error) {
	s.calls, s.gotIDs = append(s.calls, "reorder"), ids
	return []cf.Definition{*s.out}, s.err
}
func (s *stub) Values(context.Context, cf.Entity, string) ([]cf.Value, error) {
	s.calls = append(s.calls, "values")
	return s.vals, s.err
}
func (s *stub) ValuesFor(_ context.Context, _ cf.Entity, ids []string) (map[string][]cf.Value, error) {
	s.calls, s.gotIDs = append(s.calls, "valuesFor"), ids
	return map[string][]cf.Value{ids[0]: s.vals}, s.err
}
func (s *stub) SetValues(_ context.Context, _ cf.Entity, _ string, raw map[string]string) ([]cf.Value, error) {
	s.calls, s.gotRaw = append(s.calls, "set"), raw
	return s.vals, s.err
}

type modules map[settingsDomain.Module]bool

func (m modules) Enabled(_ context.Context, id settingsDomain.Module) (bool, error) { return m[id], nil }

func serve(t *testing.T, s *stub, mods modules, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := gencf.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), "t-1"))
	})
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	gencf.RegisterHandlers(g, handler.NewHandler(s, mods))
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

var allOn = modules{settingsDomain.ModuleContacts: true, settingsDomain.ModuleSales: true, settingsDomain.ModuleInvoices: true,
	settingsDomain.ModuleFinancial: true}

func region() *cf.Definition {
	return &cf.Definition{ID: defID, TenantID: "t-1", Input: cf.Input{Entity: cf.Quote, Key: "region", Labels: cf.Labels{"en": "Region", "nl": "Regio"},
		Type: cf.Select, Options: []cf.Option{{Key: "north", Labels: cf.Labels{"en": "North"}}}, Required: true, ShowOnPDF: true},
		CreatedAt: stamp, UpdatedAt: stamp}
}

func TestCreateCustomField(t *testing.T) {
	s := &stub{out: region()}
	w := serve(t, s, allOn, http.MethodPost, "/api/v1/custom-fields",
		`{"entity":"quote","key":"region","labels":{"en":"Region","nl":"Regio"},"type":"select","options":[{"key":"north","labels":{"en":"North"}}],"required":true,"show_on_pdf":true}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, cf.Quote, s.gotIn.Entity)
	assert.Equal(t, "region", s.gotIn.Key)
	assert.Equal(t, []cf.Option{{Key: "north", Labels: cf.Labels{"en": "North"}}}, s.gotIn.Options)
	assert.True(t, s.gotIn.Required && s.gotIn.ShowOnPDF)

	w = serve(t, s, allOn, http.MethodPost, "/api/v1/custom-fields", `{"entity":"product","key":"x","labels":{"en":"X"},"type":"text","options":null,"required":false,"show_on_pdf":false}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "the contract refuses an unknown kind of record")
}

func TestCustomField_errors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{cf.ErrAdminOnly, http.StatusForbidden, "CUSTOM_FIELD_ADMIN_ONLY"},
		{cf.ErrKeyTaken, http.StatusConflict, "CUSTOM_FIELD_KEY_TAKEN"},
		{cf.ErrTypeFixed, http.StatusConflict, "CUSTOM_FIELD_TYPE_FIXED"},
		{cf.ErrNotFound, http.StatusNotFound, "CUSTOM_FIELD_NOT_FOUND"},
		{cf.ErrOptionsRequired, http.StatusUnprocessableEntity, "CUSTOM_FIELD_OPTIONS_REQUIRED"},
	}
	for _, c := range cases {
		w := serve(t, &stub{err: c.err}, allOn, http.MethodPut, "/api/v1/custom-fields/"+defID, `{"labels":{"en":"Region"},"type":"text","options":null,"required":false,"show_on_pdf":false}`)
		assert.Equal(t, c.status, w.Code)
		assert.Contains(t, w.Body.String(), c.code)
	}
}

func TestListArchiveRestoreReorder(t *testing.T) {
	s := &stub{out: region()}
	w := serve(t, s, allOn, http.MethodGet, "/api/v1/custom-fields?entity=quote", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = serve(t, s, allOn, http.MethodPost, "/api/v1/custom-fields/"+defID+"/archive", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = serve(t, s, allOn, http.MethodPost, "/api/v1/custom-fields/"+defID+"/restore", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = serve(t, s, allOn, http.MethodPut, "/api/v1/custom-fields/order", fmt.Sprintf(`{"entity":"quote","ids":[%q]}`, defID))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{defID}, s.gotIDs)
	assert.Equal(t, []string{"list", "archive", "restore", "reorder"}, s.calls)
}

func TestValues(t *testing.T) {
	text := "north"
	s := &stub{vals: []cf.Value{{DefinitionID: defID, Text: &text}}}
	w := serve(t, s, allOn, http.MethodPut, "/api/v1/custom-field-values/quote/"+recID, fmt.Sprintf(`{"values":{%q:"north"}}`, defID))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, map[string]string{defID: "north"}, s.gotRaw)
	var body gencf.CustomFieldValuesResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, []gencf.CustomFieldValue{{FieldId: defID, Value: "north"}}, *body.Data)

	w = serve(t, s, allOn, http.MethodGet, "/api/v1/custom-field-values/quote/"+recID, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = serve(t, s, allOn, http.MethodGet, "/api/v1/custom-field-values/quote?ids="+recID, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{recID}, s.gotIDs)

	w = serve(t, &stub{err: cf.ErrFixed}, allOn, http.MethodPut, "/api/v1/custom-field-values/invoice/"+recID, `{"values":{}}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "CUSTOM_FIELDS_FIXED")
}

func TestValues_follow_the_module_of_the_record(t *testing.T) {
	s := &stub{}
	w := serve(t, s, modules{settingsDomain.ModuleSales: true}, http.MethodGet, "/api/v1/custom-field-values/invoice/"+recID, "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "MODULE_OFF")
	assert.Empty(t, s.calls)
}
