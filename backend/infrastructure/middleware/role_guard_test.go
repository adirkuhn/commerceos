package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type fakePermissions struct {
	granted map[iamDomain.Rule]bool
	err     error
	asked   []iamDomain.Rule
}

func (f *fakePermissions) HasPermission(_ context.Context, _ string, rule iamDomain.Rule) (bool, error) {
	f.asked = append(f.asked, rule)
	return f.granted[rule], f.err
}

var testAccess = middleware.RouteAccess{
	Systems: map[string]middleware.System{
		"invoices":         {Name: "oms"},
		"pms":              {Name: "pms", Namespace: true},
		"picking-sessions": {Name: "wms"},
	},
	Staff: []string{"POST /api/v1/picking-sessions/:id/scan"},
	Read:  []string{"POST /api/v1/invoices/bulk/pdf"},
}

func guardedRouter(t *testing.T, role middleware.Role, perms middleware.PermissionChecker) *gin.Engine {
	t.Helper()
	r := gin.New()
	r.Use(func(c *gin.Context) {
		claims := validClaims()
		claims.Role = role
		token := makeToken(t, claims)
		c.Request.Header.Set("Authorization", "Bearer "+token)
	})
	r.Use(middleware.JWT([]byte(testSecret)))
	r.Use(middleware.RoleGuard(testAccess, perms))
	ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
	r.GET("/api/v1/invoices", ok)
	r.POST("/api/v1/invoices", ok)
	r.POST("/api/v1/invoices/:id/send", ok)
	r.DELETE("/api/v1/invoices/:id", ok)
	r.PATCH("/api/v1/pms/products/:id", ok)
	r.POST("/api/v1/invoices/bulk/pdf", ok)
	r.POST("/api/v1/picking-sessions/:id/scan", ok)
	return r
}

func call(r *gin.Engine, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func errorOf(t *testing.T, w *httptest.ResponseRecorder) middleware.APIError {
	t.Helper()
	var body middleware.APIResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.NotNil(t, body.Error)
	return *body.Error
}

func TestRoleGuard_customerUserWithoutRuleIsRefusedWrites(t *testing.T) {
	r := guardedRouter(t, middleware.RoleCustomerUser, &fakePermissions{})
	for _, tc := range []struct{ method, path, rule string }{
		{http.MethodPost, "/api/v1/invoices", "oms.invoices.create"},
		{http.MethodPost, "/api/v1/invoices/11111111-1111-1111-1111-111111111111/send", "oms.invoices.send"},
		{http.MethodDelete, "/api/v1/invoices/11111111-1111-1111-1111-111111111111", "oms.invoices.delete"},
		{http.MethodPatch, "/api/v1/pms/products/11111111-1111-1111-1111-111111111111", "pms.products.update"},
	} {
		w := call(r, tc.method, tc.path)
		require.Equal(t, http.StatusForbidden, w.Code, "%s %s", tc.method, tc.path)
		e := errorOf(t, w)
		assert.Equal(t, "READ_ONLY_ROLE", e.Code)
		assert.Equal(t, tc.rule, e.Detail, "the refusal names the rule that would grant it")
	}
}

func TestRoleGuard_customerUserReadsStaffAndReadPosts(t *testing.T) {
	perms := &fakePermissions{}
	r := guardedRouter(t, middleware.RoleCustomerUser, perms)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodGet, "/api/v1/invoices").Code)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/invoices/bulk/pdf").Code)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/picking-sessions/x/scan").Code)
	assert.Empty(t, perms.asked, "reads and staff work need no rule lookup")
}

func TestRoleGuard_customerUserWithTheRuleMayWrite(t *testing.T) {
	perms := &fakePermissions{granted: map[iamDomain.Rule]bool{"oms.invoices.create": true}}
	r := guardedRouter(t, middleware.RoleCustomerUser, perms)
	assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/invoices").Code)
	assert.Equal(t, http.StatusForbidden, call(r, http.MethodDelete, "/api/v1/invoices/x").Code,
		"one rule grants only its own write")
}

func TestRoleGuard_ownerAdminAndSuperAdminWrite(t *testing.T) {
	for _, role := range []middleware.Role{middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin} {
		perms := &fakePermissions{}
		r := guardedRouter(t, role, perms)
		assert.Equal(t, http.StatusNoContent, call(r, http.MethodPost, "/api/v1/invoices").Code, role)
		assert.Empty(t, perms.asked, role)
	}
}

func TestRoleGuard_unknownRoleIsRefused(t *testing.T) {
	r := guardedRouter(t, middleware.Role("guest"), &fakePermissions{})
	assert.Equal(t, http.StatusForbidden, call(r, http.MethodPost, "/api/v1/invoices").Code)
}

func TestRoleGuard_permissionLookupFailureIs500(t *testing.T) {
	r := guardedRouter(t, middleware.RoleCustomerUser, &fakePermissions{err: errors.New("db down")})
	assert.Equal(t, http.StatusInternalServerError, call(r, http.MethodPost, "/api/v1/invoices").Code)
}

func TestRouteAccess_Rule(t *testing.T) {
	for _, tc := range []struct{ method, path, rule string }{
		{http.MethodPost, "/api/v1/invoices", "oms.invoices.create"},
		{http.MethodPost, "/api/v1/invoices/:id", "oms.invoices.create"},
		{http.MethodPut, "/api/v1/invoices/:id", "oms.invoices.update"},
		{http.MethodPost, "/api/v1/invoices/:id/send", "oms.invoices.send"},
		{http.MethodPost, "/api/v1/pms/products", "pms.products.create"},
		{http.MethodPost, "/api/v1/pms/products/:id/merge-preview", "pms.products.merge_preview"},
		{http.MethodDelete, "/api/v1/pms", "pms.pms.delete"},
	} {
		rule, err := testAccess.Rule(tc.method, tc.path)
		require.NoError(t, err, tc.path)
		assert.Equal(t, iamDomain.Rule(tc.rule), rule, "%s %s", tc.method, tc.path)
	}
	_, err := testAccess.Rule(http.MethodPost, "/api/v1/unknown")
	assert.Error(t, err, "a path whose first segment has no system is unclassified")
}
