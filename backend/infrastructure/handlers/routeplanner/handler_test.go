package routeplanner_test

import (
	"bytes"
	"context"
	"errors"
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

	genrouteplanner "github.com/adirkuhn/commerceos/api/routeplanner"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/routeplanner"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func init() { gin.SetMode(gin.TestMode) }

type stubConnect struct {
	gotKey string
	err    error
}

func (s *stubConnect) Execute(_ context.Context, key string) (*integrationsDomain.Connection, error) {
	s.gotKey = key
	if s.err != nil {
		return nil, s.err
	}
	return &integrationsDomain.Connection{ID: "conn-1", Provider: integrationsDomain.ProviderOpenRouteService, Status: integrationsDomain.StatusConnected}, nil
}

type stubTest struct {
	gotID string
	err   error
}

func (s *stubTest) Execute(_ context.Context, id string) (*integrationsDomain.Connection, error) {
	s.gotID = id
	conn := &integrationsDomain.Connection{ID: id, Provider: integrationsDomain.ProviderOpenRouteService, Status: integrationsDomain.StatusConnected}
	return conn, s.err
}

// router mounts the API as main.go does: JWT, owners and admins only, the
// spec validator.
func router(t *testing.T, h *handler.Handler) *gin.Engine {
	spec, err := genrouteplanner.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte("s")))
	g.Use(middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genrouteplanner.RegisterHandlers(g, h)
	return r
}

func do(t *testing.T, r *gin.Engine, path, body string, role middleware.Role) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "8d0c3f4e-1a2b-4c5d-9e8f-7a6b5c4d3e2f", Role: role,
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte("s"))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

const connectPath = "/api/v1/integrations/openrouteservice/connect"

func TestConnectOpenRouteService(t *testing.T) {
	connect := &stubConnect{}
	r := router(t, handler.NewHandler(connect, &stubTest{}))

	w := do(t, r, connectPath, `{"api_key":"abc"}`, middleware.RoleCustomerAdmin)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "abc", connect.gotKey)
	assert.Contains(t, w.Body.String(), `"provider":"openrouteservice"`)
	assert.NotContains(t, w.Body.String(), "abc", "the key is never sent back")
}

func TestConnectOpenRouteService_Errors(t *testing.T) {
	r := router(t, handler.NewHandler(&stubConnect{}, &stubTest{}))
	assert.Equal(t, http.StatusUnauthorized, do(t, r, connectPath, `{"api_key":"abc"}`, "").Code)
	assert.Equal(t, http.StatusForbidden, do(t, r, connectPath, `{"api_key":"abc"}`, middleware.RoleCustomerUser).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, r, connectPath, `{"api_key":""}`, middleware.RoleCustomerOwner).Code)

	refused := router(t, handler.NewHandler(&stubConnect{err: fmt.Errorf("x: %w", integrationsDomain.ErrOpenRouteServiceKeyInvalid)}, &stubTest{}))
	w := do(t, refused, connectPath, `{"api_key":"bad"}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "OPENROUTESERVICE_KEY_INVALID")

	down := router(t, handler.NewHandler(&stubConnect{err: fmt.Errorf("%w: %w", integrationsDomain.ErrConnectionTestFailed, errors.New("timeout"))}, &stubTest{}))
	assert.Equal(t, http.StatusBadGateway, do(t, down, connectPath, `{"api_key":"k"}`, middleware.RoleCustomerOwner).Code)
}

func TestTestOpenRouteService(t *testing.T) {
	test := &stubTest{}
	r := router(t, handler.NewHandler(&stubConnect{}, test))

	w := do(t, r, "/api/v1/integrations/openrouteservice/connections/conn-9/test", "", middleware.RoleCustomerOwner)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "conn-9", test.gotID)
}

func TestTestOpenRouteService_Errors(t *testing.T) {
	path := "/api/v1/integrations/openrouteservice/connections/c/test"
	for name, tc := range map[string]struct {
		err    error
		status int
	}{
		"not found":       {integrationsDomain.ErrConnectionNotFound, http.StatusNotFound},
		"other provider":  {integrationsDomain.ErrNotOpenRouteService, http.StatusUnprocessableEntity},
		"planner down":    {fmt.Errorf("%w: down", integrationsDomain.ErrConnectionTestFailed), http.StatusBadGateway},
		"unexpected fail": {errors.New("db"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			r := router(t, handler.NewHandler(&stubConnect{}, &stubTest{err: tc.err}))
			assert.Equal(t, tc.status, do(t, r, path, "", middleware.RoleCustomerOwner).Code)
		})
	}
	r := router(t, handler.NewHandler(&stubConnect{}, &stubTest{}))
	assert.Equal(t, http.StatusForbidden, do(t, r, path, "", middleware.RoleCustomerUser).Code)
}
