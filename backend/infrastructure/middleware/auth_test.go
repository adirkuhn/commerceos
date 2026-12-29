package middleware_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

const testSecret = "test-secret-key"

func init() {
	gin.SetMode(gin.TestMode)
}

func makeToken(t *testing.T, claims middleware.Claims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := token.SignedString([]byte(testSecret))
	require.NoError(t, err)
	return s
}

func validClaims() middleware.Claims {
	return middleware.Claims{
		UserID:   "4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03",
		TenantID: "9b2e7c41-3d5a-4f68-b1c9-7e0a2d4f6b85",
		Role:     middleware.RoleCustomerOwner,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
}

func newRouter(secret string) *gin.Engine {
	r := gin.New()
	r.Use(middleware.JWT([]byte(secret)))
	r.GET("/test", func(c *gin.Context) {
		claims := middleware.ClaimsFromGin(c)
		c.JSON(http.StatusOK, gin.H{"user_id": claims.UserID, "role": claims.Role})
	})
	return r
}

func TestJWT_valid_token(t *testing.T) {
	token := makeToken(t, validClaims())
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	newRouter(testSecret).ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestJWT_missing_header(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)

	newRouter(testSecret).ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestJWT_wrong_secret(t *testing.T) {
	token := makeToken(t, validClaims())
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	newRouter("wrong-secret").ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestJWT_expired_token(t *testing.T) {
	claims := validClaims()
	claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
	token := makeToken(t, claims)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	newRouter(testSecret).ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestJWT_malformed_bearer(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Token abc123") // wrong scheme

	newRouter(testSecret).ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestRequireRole_matching(t *testing.T) {
	token := makeToken(t, validClaims())

	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.Use(middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin))
	r.GET("/test", func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRequireRole_forbidden(t *testing.T) {
	claims := validClaims()
	claims.Role = middleware.RoleCustomerUser
	token := makeToken(t, claims)

	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.Use(middleware.RequireRole(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin))
	r.GET("/test", func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestJWT_super_admin_sets_bypass(t *testing.T) {
	claims := validClaims()
	claims.Role = middleware.RoleSuperAdmin
	claims.TenantID = ""
	token := makeToken(t, claims)

	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.GET("/test", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"role": middleware.ClaimsFromGin(c).Role})
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestJWT_superAdminWithTenantID_stillSetsTenantContext(t *testing.T) {
	// lm2 always resolves a company on login, even for super_admin — the
	// tenant must still land in context (for code that needs a concrete
	// tenant), alongside the bypass flag (for RLS).
	claims := validClaims()
	claims.Role = middleware.RoleSuperAdmin
	claims.TenantID = "9b2e7c41-3d5a-4f68-b1c9-7e0a2d4f6b85"
	token := makeToken(t, claims)

	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.GET("/test", func(c *gin.Context) {
		ctx := c.Request.Context()
		c.JSON(http.StatusOK, gin.H{
			"tenant_id":      tenant.IDFromContext(ctx),
			"is_super_admin": tenant.IsSuperAdmin(ctx),
		})
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"tenant_id":"9b2e7c41-3d5a-4f68-b1c9-7e0a2d4f6b85"`)
	assert.Contains(t, w.Body.String(), `"is_super_admin":true`)
}

func writeGuardRouter() *gin.Engine {
	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.Use(middleware.RequireRoleForWrites(middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleSuperAdmin))
	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	r.GET("/settings", ok)
	r.PUT("/settings", ok)
	r.PATCH("/settings", ok)
	r.POST("/settings", ok)
	r.DELETE("/settings", ok)
	return r
}

func TestRequireRoleForWrites_readOnlyRoleCanRead(t *testing.T) {
	claims := validClaims()
	claims.Role = middleware.RoleCustomerUser
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

	writeGuardRouter().ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRequireRoleForWrites_readOnlyRoleCannotWrite(t *testing.T) {
	claims := validClaims()
	claims.Role = middleware.RoleCustomerUser
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodPost, http.MethodDelete} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/settings", nil)
		req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

		writeGuardRouter().ServeHTTP(w, req)

		assert.Equal(t, http.StatusForbidden, w.Code, method)
	}
}

func TestRequireRoleForWrites_allowedRoleCanWrite(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/settings", nil)
	req.Header.Set("Authorization", "Bearer "+makeToken(t, validClaims()))

	writeGuardRouter().ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestJWT_propagatesRoleToRequestContext(t *testing.T) {
	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.GET("/role", func(c *gin.Context) {
		c.String(http.StatusOK, string(tenant.RoleFromContext(c.Request.Context())))
	})
	claims := validClaims()
	claims.Role = middleware.RoleCustomerAdmin
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/role", nil)
	req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

	r.ServeHTTP(w, req)

	assert.Equal(t, "customer_admin", w.Body.String())
}

func TestJWT_propagatesUserIDToRequestContext(t *testing.T) {
	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.GET("/me", func(c *gin.Context) {
		c.String(http.StatusOK, tenant.UserIDFromContext(c.Request.Context()))
	})
	claims := validClaims()
	claims.UserID = "0b7e4d2c-3a1f-4c9e-9d8b-6f2a5c1e7b40"
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

	r.ServeHTTP(w, req)

	assert.Equal(t, "0b7e4d2c-3a1f-4c9e-9d8b-6f2a5c1e7b40", w.Body.String())
}

// QA6 (#239): every user id is a uuid. A token whose user_id is not one
// (or has none) names no user: refused as unauthorized, not sent on to
// Postgres to fail with a 500.
func TestJWT_refusesAUserIDThatIsNotAUUID(t *testing.T) {
	for _, id := range []string{"user-123", "", "not a uuid", "4f8c2a6e9b1d4e3a8c7f2d5b6a9e1f0"} {
		t.Run(id, func(t *testing.T) {
			claims := validClaims()
			claims.UserID = id
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

			newRouter(testSecret).ServeHTTP(w, req)

			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.Contains(t, w.Body.String(), "UNAUTHORIZED")
		})
	}
}

// QA7 (#244): only the standard 36-character form names a user.
// uuid.Parse also reads a urn, braces and the 32 digits without dashes;
// such an id would be stored as sent and miss the "who made this"
// comparisons (a draft's maker, per-user idempotency keys).
func TestJWT_refusesANonStandardUUIDForm(t *testing.T) {
	for _, id := range []string{
		"urn:uuid:4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03",
		"{4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03}",
		"4f8c2a6e9b1d4e3a8c7f2d5b6a9e1f03",
		"4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03 ",
	} {
		t.Run(id, func(t *testing.T) {
			claims := validClaims()
			claims.UserID = id
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

			newRouter(testSecret).ServeHTTP(w, req)

			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.Contains(t, w.Body.String(), "UNAUTHORIZED")
		})
	}
}

// An upper-case id is the same user: let in, and passed on in the
// canonical lower-case form, so it compares equal to the stored one.
func TestJWT_upperCaseUserIDIsPassedOnLowerCase(t *testing.T) {
	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.GET("/me", func(c *gin.Context) {
		c.String(http.StatusOK, tenant.UserIDFromContext(c.Request.Context())+" "+middleware.ClaimsFromGin(c).UserID)
	})
	claims := validClaims()
	claims.UserID = "0B7E4D2C-3A1F-4C9E-9D8B-6F2A5C1E7B40"
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "0b7e4d2c-3a1f-4c9e-9d8b-6f2a5c1e7b40 0b7e4d2c-3a1f-4c9e-9d8b-6f2a5c1e7b40", w.Body.String())
}

func TestJWT_propagatesTheTokenKindToRequestContext(t *testing.T) {
	for _, kind := range []string{"", "scanner", "device", "foo"} {
		t.Run("kind="+kind, func(t *testing.T) {
			r := gin.New()
			r.Use(middleware.JWT([]byte(testSecret)))
			r.GET("/kind", func(c *gin.Context) {
				c.String(http.StatusOK, string(tenant.TokenKindFromContext(c.Request.Context())))
			})
			claims := validClaims()
			claims.Kind = tenant.TokenKind(kind)
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/kind", nil)
			req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

			r.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, kind, w.Body.String())
		})
	}
}

func TestFileLinkToken_opensOnlyItsPathForReading(t *testing.T) {
	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	ok := func(c *gin.Context) {
		claims := middleware.ClaimsFromGin(c)
		c.String(http.StatusOK, claims.UserID+" "+string(claims.Role))
	}
	r.GET("/api/v1/invoices/:id/pdf", ok)
	r.POST("/api/v1/invoices/:id/pdf", ok)
	r.GET("/api/v1/invoices/:id", ok)
	from := validClaims()
	ticket, err := middleware.FileLinkToken([]byte(testSecret), &from, "/api/v1/invoices/1/pdf", time.Now().Add(2*time.Minute))
	require.NoError(t, err)

	call := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+ticket)
		r.ServeHTTP(w, req)
		return w
	}
	w := call(http.MethodGet, "/api/v1/invoices/1/pdf")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, from.UserID+" "+string(from.Role), w.Body.String(), "as the user who made it")
	assert.Equal(t, http.StatusUnauthorized, call(http.MethodGet, "/api/v1/invoices/1").Code, "another route")
	assert.Equal(t, http.StatusUnauthorized, call(http.MethodGet, "/api/v1/invoices/2/pdf").Code, "another record")
	assert.Equal(t, http.StatusUnauthorized, call(http.MethodPost, "/api/v1/invoices/1/pdf").Code, "a write")
}

func TestFileLinkToken_expiresWithTheSessionAtTheLatest(t *testing.T) {
	from := validClaims()
	from.ExpiresAt = jwt.NewNumericDate(time.Now().Add(30 * time.Second))
	ticket, err := middleware.FileLinkToken([]byte(testSecret), &from, "/api/v1/quotes/1/pdf", time.Now().Add(2*time.Minute))
	require.NoError(t, err)
	claims, err := middleware.ParseFileLink([]byte(testSecret), ticket)
	require.NoError(t, err)
	assert.Equal(t, from.ExpiresAt.Unix(), claims.ExpiresAt.Unix())
	assert.Equal(t, "/api/v1/quotes/1/pdf", claims.Path)
}

func TestParseFileLink_refusesASessionTokenAndAnExpiredLink(t *testing.T) {
	_, err := middleware.ParseFileLink([]byte(testSecret), makeToken(t, validClaims()))
	assert.Error(t, err, "a session token is no link")

	from := validClaims()
	expired, err := middleware.FileLinkToken([]byte(testSecret), &from, "/api/v1/quotes/1/pdf", time.Now().Add(-time.Minute))
	require.NoError(t, err)
	_, err = middleware.ParseFileLink([]byte(testSecret), expired)
	assert.Error(t, err)

	_, err = middleware.ParseFileLink([]byte("other secret"), expired)
	assert.Error(t, err)
}

// linkKey is the key file links are signed with, as the review set it:
// HMAC-SHA256(JWT secret, "commerceos/file-link").
func linkKey() []byte {
	m := hmac.New(sha256.New, []byte(testSecret))
	m.Write([]byte("commerceos/file-link"))
	return m.Sum(nil)
}

func signWith(t *testing.T, key []byte, claims middleware.Claims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(key)
	require.NoError(t, err)
	return s
}

func TestFileLinkToken_isSignedWithItsOwnKeyNotTheSessionSecret(t *testing.T) {
	from := validClaims()
	ticket, err := middleware.FileLinkToken([]byte(testSecret), &from, "/api/v1/quotes/1/pdf", time.Now().Add(time.Minute))
	require.NoError(t, err)

	_, err = jwt.Parse(ticket, func(*jwt.Token) (any, error) { return []byte(testSecret), nil })
	assert.Error(t, err, "another holder of the JWT secret cannot take it for a session")
	claims := &middleware.Claims{}
	_, err = jwt.ParseWithClaims(ticket, claims, func(*jwt.Token) (any, error) { return linkKey(), nil })
	require.NoError(t, err)
	assert.Equal(t, jwt.ClaimStrings{"file-link"}, claims.Audience)
}

func TestParseFileLink_refusesWhatIsNotALinksTicket(t *testing.T) {
	withPath := validClaims()
	withPath.Path = "/api/v1/quotes/1/pdf"
	withPath.Audience = jwt.ClaimStrings{"file-link"}
	_, err := middleware.ParseFileLink([]byte(testSecret), makeToken(t, withPath))
	assert.Error(t, err, "signed with the session secret, though it names a path")

	noAudience := validClaims()
	noAudience.Path = "/api/v1/quotes/1/pdf"
	_, err = middleware.ParseFileLink([]byte(testSecret), signWith(t, linkKey(), noAudience))
	assert.Error(t, err, "no file-link audience")

	noPath := validClaims()
	noPath.Audience = jwt.ClaimStrings{"file-link"}
	_, err = middleware.ParseFileLink([]byte(testSecret), signWith(t, linkKey(), noPath))
	assert.Error(t, err, "no path")

	// Nor does the JWT middleware take them as a session.
	for name, tok := range map[string]string{"no audience": signWith(t, linkKey(), noAudience), "no path": signWith(t, linkKey(), noPath)} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		newRouter(testSecret).ServeHTTP(w, req)
		assert.Equal(t, http.StatusUnauthorized, w.Code, name)
	}
}

// A token names the tenant whose rows it reads: without one, tenant.WithTenant
// would run with no tenant set. Only super_admin works across tenants, and
// that comes from its role, never from a missing or odd tenant id.
func TestJWT_refusesATenantRoleWithoutAValidTenantID(t *testing.T) {
	roles := []middleware.Role{middleware.RoleCustomerOwner, middleware.RoleCustomerAdmin, middleware.RoleCustomerUser}
	for _, role := range roles {
		for _, id := range []string{"", "bypass_rls", "tenant-456", "9B2E7C41-3D5A-4F68-B1C9-7E0A2D4F6B8"} {
			t.Run(string(role)+"/"+id, func(t *testing.T) {
				claims := validClaims()
				claims.Role = role
				claims.TenantID = id
				w := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/test", nil)
				req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

				newRouter(testSecret).ServeHTTP(w, req)

				assert.Equal(t, http.StatusUnauthorized, w.Code)
			})
		}
	}
}

func TestJWT_refusesASuperAdminWithAMalformedTenantID(t *testing.T) {
	claims := validClaims()
	claims.Role = middleware.RoleSuperAdmin
	claims.TenantID = "bypass_rls"
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

	newRouter(testSecret).ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestJWT_upperCaseTenantIDIsPassedOnLowerCase(t *testing.T) {
	claims := validClaims()
	claims.TenantID = "9B2E7C41-3D5A-4F68-B1C9-7E0A2D4F6B85"
	r := gin.New()
	r.Use(middleware.JWT([]byte(testSecret)))
	r.GET("/test", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"tenant_id": tenant.IDFromContext(c.Request.Context())})
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Authorization", "Bearer "+makeToken(t, claims))

	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"tenant_id":"9b2e7c41-3d5a-4f68-b1c9-7e0a2d4f6b85"`)
}
