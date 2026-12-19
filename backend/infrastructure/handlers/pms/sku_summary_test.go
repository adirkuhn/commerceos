package pms_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genpms "github.com/adirkuhn/commerceos/api/pms"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubGetSKUSummary struct {
	out   *apppms.SKUSummary
	err   error
	gotID string
}

func (s *stubGetSKUSummary) Execute(_ context.Context, id string) (*apppms.SKUSummary, error) {
	s.gotID = id
	return s.out, s.err
}

type stubModules struct{ on bool }

func (m stubModules) Enabled(_ context.Context, _ settingsDomain.Module) (bool, error) {
	return m.on, nil
}

const summaryJWTSecret = "s"

// newSecuredRouter mounts the PMS routes behind the same middleware as
// cmd/api: JWT, then the catalog module gate.
func newSecuredRouter(s *stubs, catalogOn bool) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(summaryJWTSecret)))
	g.Use(middleware.RequireModule(stubModules{on: catalogOn}, settingsDomain.ModuleCatalog))
	genpms.RegisterHandlers(g, newTestHandler(s))
	return r
}

func bearerFor(t *testing.T, role middleware.Role) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "8d0c3f4e-1a2b-4c5d-9e8f-7a6b5c4d3e2f", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(summaryJWTSecret))
	require.NoError(t, err)
	return "Bearer " + tok
}

func getSKUSummary(t *testing.T, r *gin.Engine, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pms/skus/sku-1", nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestGetSKUSummary_returnsTheSummary(t *testing.T) {
	sale := int64(400)
	s := &stubs{getSKUSummary: stubGetSKUSummary{out: &apppms.SKUSummary{
		ID: "sku-1", SKUCode: "FAR-500", ProductID: "p-1", ProductName: "Farofa", VariantID: "v-1", VariantName: "500 g",
		UnitType: pmsDomain.SKUUnitTypeUnit, PriceMinorUnits: 450, SalePriceMinorUnits: &sale, CurrencyCode: "EUR",
	}}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pms/skus/sku-1", nil)
	w := httptest.NewRecorder()
	newTestRouter(s).ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assertMatchesPMSContract(t, req, w)
	assert.Equal(t, "sku-1", s.getSKUSummary.gotID)
	assert.JSONEq(t, `{"data":{"id":"sku-1","sku_code":"FAR-500","product_id":"p-1","product_name":"Farofa","variant_id":"v-1","variant_name":"500 g",
		"unit_type":"unit","price_minor_units":450,"sale_price_minor_units":400,"currency_code":"EUR"}}`, w.Body.String())
}

func TestGetSKUSummary_unknownSKUIs404(t *testing.T) {
	s := &stubs{getSKUSummary: stubGetSKUSummary{err: pmsDomain.ErrSKUNotFound}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pms/skus/sku-1", nil)
	w := httptest.NewRecorder()
	newTestRouter(s).ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assertMatchesPMSContract(t, req, w)
}

func TestGetSKUSummary_otherErrorsAre500(t *testing.T) {
	s := &stubs{getSKUSummary: stubGetSKUSummary{err: errors.New("db down")}}
	w := getSKUSummary(t, newTestRouter(s), "")

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "db down")
}

func TestGetSKUSummary_needsAToken(t *testing.T) {
	s := &stubs{getSKUSummary: stubGetSKUSummary{out: &apppms.SKUSummary{ID: "sku-1"}}}

	w := getSKUSummary(t, newSecuredRouter(s, true), "")

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, s.getSKUSummary.gotID)
}

// Like every PMS read, any signed-in role may look a SKU up; there is no
// role that is refused (403), so a read-only user gets the summary.
func TestGetSKUSummary_isOpenToEveryRole(t *testing.T) {
	for _, role := range []middleware.Role{middleware.RoleCustomerUser, middleware.RoleCustomerAdmin, middleware.RoleCustomerOwner} {
		s := &stubs{getSKUSummary: stubGetSKUSummary{out: &apppms.SKUSummary{ID: "sku-1"}}}

		w := getSKUSummary(t, newSecuredRouter(s, true), bearerFor(t, role))

		assert.Equal(t, http.StatusOK, w.Code, role)
	}
}

func TestGetSKUSummary_isGoneWhileTheCatalogIsOff(t *testing.T) {
	s := &stubs{getSKUSummary: stubGetSKUSummary{out: &apppms.SKUSummary{ID: "sku-1"}}}

	w := getSKUSummary(t, newSecuredRouter(s, false), bearerFor(t, middleware.RoleCustomerAdmin))

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "MODULE_OFF")
	assert.Empty(t, s.getSKUSummary.gotID)
}
