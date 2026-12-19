package shippingsetup_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gensetup "github.com/adirkuhn/commerceos/api/shippingsetup"
	appshipping "github.com/adirkuhn/commerceos/application/shipping"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/shippingsetup"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func init() { gin.SetMode(gin.TestMode) }

const (
	carrierID = "3f2b8c1a-9d4e-4f6a-8b7c-1e2d3c4b5a69"
	mappingID = "7a6b5c4d-3e2f-4a1b-9c8d-0e1f2a3b4c5d"
)

type stubCarriers struct {
	err     error
	created string
	renamed [2]string
	deleted string
}

func (s *stubCarriers) List(context.Context) ([]shippingDomain.CarrierInfo, error) {
	return append(shippingDomain.BuiltInCarriers(), shippingDomain.CarrierInfo{Key: carrierID, Name: "Snel"}), s.err
}

func (s *stubCarriers) Create(_ context.Context, name string) (*shippingDomain.CustomCarrier, error) {
	s.created = name
	return &shippingDomain.CustomCarrier{ID: carrierID, Name: name}, s.err
}

func (s *stubCarriers) Rename(_ context.Context, id, name string) (*shippingDomain.CustomCarrier, error) {
	s.renamed = [2]string{id, name}
	return &shippingDomain.CustomCarrier{ID: id, Name: name}, s.err
}

func (s *stubCarriers) Delete(_ context.Context, id string) error {
	s.deleted = id
	return s.err
}

type stubProviders struct {
	err error
	set []any
}

func (s *stubProviders) List(context.Context) ([]appshipping.ShippingProvider, error) {
	return []appshipping.ShippingProvider{
		{ID: "conn-1", Kind: "myparcel", Enabled: true, Carriers: []shippingDomain.CarrierKey{"postnl", "dpd"}},
		{ID: "internal", Kind: "internal", Enabled: false, Carriers: []shippingDomain.CarrierKey{"own"}},
	}, nil
}

func (s *stubProviders) SetEnabled(_ context.Context, id string, enabled bool) error {
	s.set = []any{id, enabled}
	return s.err
}

type stubMappings struct {
	err     error
	created shippingDomain.MethodMappingInput
	updated string
	deleted string
}

var mapping = shippingDomain.MethodMapping{ID: mappingID, ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"conn-1"},
	CreatedAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}

func (s *stubMappings) List(context.Context) ([]shippingDomain.MethodMapping, error) {
	return []shippingDomain.MethodMapping{mapping}, s.err
}

func (s *stubMappings) Create(_ context.Context, in shippingDomain.MethodMappingInput) (*shippingDomain.MethodMapping, error) {
	s.created = in
	m := mapping
	return &m, s.err
}

func (s *stubMappings) Update(_ context.Context, id string, _ shippingDomain.MethodMappingInput) (*shippingDomain.MethodMapping, error) {
	s.updated = id
	m := mapping
	return &m, s.err
}

func (s *stubMappings) Suggest(_ context.Context, method string) (shippingDomain.Suggestion, error) {
	if method != "flat_rate" {
		return shippingDomain.Suggestion{}, s.err
	}
	id := shippingDomain.CarrierPostNL
	return shippingDomain.Suggestion{Mapped: true, ProviderID: "conn-1", Carrier: "postnl", CarrierID: &id}, s.err
}

func (s *stubMappings) Delete(_ context.Context, id string) error {
	s.deleted = id
	return s.err
}

func newRouter(t *testing.T, uc shippingsetup.UseCases) *gin.Engine {
	t.Helper()
	spec, err := gensetup.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte("s")))
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	gensetup.RegisterHandlers(g, shippingsetup.NewHandler(uc))
	return r
}

func do(t *testing.T, r *gin.Engine, method, path, body string, withToken bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if withToken {
		s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "8d0c3f4e-1a2b-4c5d-9e8f-7a6b5c4d3e2f", Role: middleware.RoleCustomerAdmin,
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte("s"))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+s)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCarrierRoutes(t *testing.T) {
	carriers := &stubCarriers{}
	r := newRouter(t, shippingsetup.UseCases{Carriers: carriers, Providers: &stubProviders{}, Mappings: &stubMappings{}})

	w := do(t, r, http.MethodGet, "/api/v1/shipping/carriers", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list gensetup.CarrierListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	assert.Equal(t, gensetup.Carrier{Key: "postnl", Name: "PostNL", BuiltIn: true}, list.Data[0])
	assert.Equal(t, gensetup.Carrier{Key: carrierID, Name: "Snel"}, list.Data[len(list.Data)-1])

	w = do(t, r, http.MethodPost, "/api/v1/shipping/carriers", `{"name":"Snel"}`, true)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "Snel", carriers.created)

	w = do(t, r, http.MethodPut, "/api/v1/shipping/carriers/"+carrierID, `{"name":"Snel BV"}`, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, [2]string{carrierID, "Snel BV"}, carriers.renamed)

	w = do(t, r, http.MethodDelete, "/api/v1/shipping/carriers/"+carrierID, "", true)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, carrierID, carriers.deleted)
}

func TestProviderRoutes(t *testing.T) {
	providers := &stubProviders{}
	r := newRouter(t, shippingsetup.UseCases{Carriers: &stubCarriers{}, Providers: providers, Mappings: &stubMappings{}})

	w := do(t, r, http.MethodPut, "/api/v1/shipping/providers/internal", `{"enabled":false}`, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []any{"internal", false}, providers.set)
	var list gensetup.ProviderListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data, 2)
	assert.Equal(t, []string{"postnl", "dpd"}, list.Data[0].Carriers)
	assert.False(t, list.Data[1].Enabled)
}

func TestMappingRoutes(t *testing.T) {
	mappings := &stubMappings{}
	r := newRouter(t, shippingsetup.UseCases{Carriers: &stubCarriers{}, Providers: &stubProviders{}, Mappings: mappings})
	body := `{"shipping_method":"flat_rate","carrier":"postnl","providers":["conn-1","internal"]}`

	w := do(t, r, http.MethodGet, "/api/v1/shipping/method-mappings", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"shipping_method":"flat_rate"`)

	w = do(t, r, http.MethodPost, "/api/v1/shipping/method-mappings", body, true)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, shippingDomain.MethodMappingInput{ShippingMethod: "flat_rate", Carrier: "postnl", Providers: []string{"conn-1", "internal"}}, mappings.created)

	w = do(t, r, http.MethodPut, "/api/v1/shipping/method-mappings/"+mappingID, body, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, mappingID, mappings.updated)

	w = do(t, r, http.MethodDelete, "/api/v1/shipping/method-mappings/"+mappingID, "", true)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, mappingID, mappings.deleted)
}

func TestRoutes_Errors(t *testing.T) {
	mappingBody := `{"shipping_method":"flat_rate","carrier":"dpd","providers":["conn-1"]}`
	cases := []struct {
		name, method, path, body string
		token                    bool
		err                      error
		status                   int
		code                     string
	}{
		{"no token", http.MethodGet, "/api/v1/shipping/carriers", "", false, nil, http.StatusUnauthorized, ""},
		{"not an admin", http.MethodPost, "/api/v1/shipping/carriers", `{"name":"x"}`, true, shippingDomain.ErrShippingConfigForbidden, http.StatusForbidden, "SHIPPING_CONFIG_FORBIDDEN"},
		{"empty name", http.MethodPost, "/api/v1/shipping/carriers", `{"name":""}`, true, nil, http.StatusBadRequest, ""},
		{"name taken", http.MethodPost, "/api/v1/shipping/carriers", `{"name":"DPD"}`, true, shippingDomain.ErrCarrierNameTaken, http.StatusConflict, "CARRIER_NAME_TAKEN"},
		{"unknown carrier", http.MethodDelete, "/api/v1/shipping/carriers/" + carrierID, "", true, shippingDomain.ErrCarrierNotFound, http.StatusNotFound, "CARRIER_NOT_FOUND"},
		{"carrier in use", http.MethodDelete, "/api/v1/shipping/carriers/" + carrierID, "", true, shippingDomain.ErrCarrierInUse, http.StatusConflict, "CARRIER_IN_USE"},
		{"bad carrier id", http.MethodDelete, "/api/v1/shipping/carriers/postnl", "", true, nil, http.StatusBadRequest, ""},
		{"no providers", http.MethodPost, "/api/v1/shipping/method-mappings", `{"shipping_method":"x","carrier":"dpd","providers":[]}`, true, nil, http.StatusBadRequest, ""},
		{"cant ship", http.MethodPost, "/api/v1/shipping/method-mappings", mappingBody, true, shippingDomain.ErrMappingProviderCantShip, http.StatusUnprocessableEntity, "MAPPING_PROVIDER_CANT_SHIP"},
		{"method taken", http.MethodPut, "/api/v1/shipping/method-mappings/" + mappingID, mappingBody, true, shippingDomain.ErrMappingMethodTaken, http.StatusConflict, "MAPPING_METHOD_TAKEN"},
		{"unknown mapping", http.MethodDelete, "/api/v1/shipping/method-mappings/" + mappingID, "", true, shippingDomain.ErrMappingNotFound, http.StatusNotFound, "MAPPING_NOT_FOUND"},
		{"unknown provider", http.MethodPut, "/api/v1/shipping/providers/bol-1", `{"enabled":false}`, true, shippingDomain.ErrMappingProviderUnknown, http.StatusUnprocessableEntity, "MAPPING_PROVIDER_UNKNOWN"},
		{"unexpected", http.MethodGet, "/api/v1/shipping/method-mappings", "", true, fmt.Errorf("db down"), http.StatusInternalServerError, "INTERNAL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRouter(t, shippingsetup.UseCases{
				Carriers: &stubCarriers{err: tc.err}, Providers: &stubProviders{err: tc.err}, Mappings: &stubMappings{err: tc.err},
			})
			w := do(t, r, tc.method, tc.path, tc.body, tc.token)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.code != "" {
				assert.Contains(t, w.Body.String(), tc.code)
			}
		})
	}
}

func TestSuggestRoute(t *testing.T) {
	r := newRouter(t, shippingsetup.UseCases{Carriers: &stubCarriers{}, Providers: &stubProviders{}, Mappings: &stubMappings{}})

	w := do(t, r, http.MethodGet, "/api/v1/shipping/method-mappings/suggestion?shipping_method=flat_rate", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"mapped":true,"provider_id":"conn-1","carrier":"postnl","carrier_id":1}}`, w.Body.String())

	w = do(t, r, http.MethodGet, "/api/v1/shipping/method-mappings/suggestion?shipping_method=pickup", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"mapped":false}}`, w.Body.String())

	w = do(t, r, http.MethodGet, "/api/v1/shipping/method-mappings/suggestion", "", true)
	assert.Equal(t, http.StatusBadRequest, w.Code, "a method is required")
}
