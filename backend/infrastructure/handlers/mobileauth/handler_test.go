package mobileauth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genmobileauth "github.com/adirkuhn/commerceos/api/mobileauth"
	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/mobileauth"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func init() { gin.SetMode(gin.TestMode) }

type stubExchange struct {
	out            *appiam.DeviceLogin
	err            error
	code, verifier string
}

func (s *stubExchange) Execute(_ context.Context, code, verifier string) (*appiam.DeviceLogin, error) {
	s.code, s.verifier = code, verifier
	return s.out, s.err
}

type stubSession struct {
	out   *appiam.DeviceSession
	err   error
	token string
}

func (s *stubSession) Execute(_ context.Context, token string) (*appiam.DeviceSession, error) {
	s.token = token
	return s.out, s.err
}

func router(ex *stubExchange, se *stubSession, limit int) *gin.Engine {
	r := gin.New()
	h := mobileauth.NewHandler(ex, se, "https://admin.example.com/", middleware.NewIPRateLimiter(limit, time.Minute), middleware.NewIPRateLimiter(limit, time.Minute))
	genmobileauth.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

func do(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	return body.Error.Code
}

func TestGetMobileConfig(t *testing.T) {
	w := do(router(&stubExchange{}, &stubSession{}, 10), http.MethodGet, "/api/v1/mobile/config", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"name":"CommerceOS","login_url":"https://admin.example.com/mobile-login","min_app_version":"1.0.0"},"error":null}`, w.Body.String())
}

func TestExchangeDeviceCode_success(t *testing.T) {
	exp := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	ex := &stubExchange{out: &appiam.DeviceLogin{
		DeviceID: "d1", DeviceToken: "dt", Session: appiam.DeviceSession{AccessToken: "jwt", ExpiresAt: exp},
		UserID: "u1", Role: "customer_user", TenantID: "t1", TenantName: "Shop",
	}}
	w := do(router(ex, &stubSession{}, 10), http.MethodPost, "/api/v1/iam/devices/token", map[string]string{"code": "c", "code_verifier": "v"})

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "c", ex.code)
	assert.Equal(t, "v", ex.verifier)
	assert.JSONEq(t, `{"data":{"device_id":"d1","device_token":"dt","access_token":"jwt","access_expires_at":"2030-01-01T10:00:00Z",
		"user":{"id":"u1","name":"","email":"","role":"customer_user"},"tenant":{"id":"t1","name":"Shop"}},"error":null}`, w.Body.String())
}

func TestExchangeDeviceCode_invalidCodeIs400WithItsCode(t *testing.T) {
	w := do(router(&stubExchange{err: iamDomain.ErrDeviceCodeInvalid}, &stubSession{}, 10), http.MethodPost,
		"/api/v1/iam/devices/token", map[string]string{"code": "c", "code_verifier": "wrong"})

	require.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, "DEVICE_CODE_INVALID", errorCode(t, w))
}

func TestExchangeDeviceCode_isRateLimited(t *testing.T) {
	r := router(&stubExchange{err: iamDomain.ErrDeviceCodeInvalid}, &stubSession{}, 2)
	for range 2 {
		do(r, http.MethodPost, "/api/v1/iam/devices/token", map[string]string{"code": "c", "code_verifier": "v"})
	}
	w := do(r, http.MethodPost, "/api/v1/iam/devices/token", map[string]string{"code": "c", "code_verifier": "v"})
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Equal(t, "RATE_LIMITED", errorCode(t, w))
}

func TestStartDeviceSession_success(t *testing.T) {
	exp := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	se := &stubSession{out: &appiam.DeviceSession{AccessToken: "jwt", ExpiresAt: exp}}
	w := do(router(&stubExchange{}, se, 10), http.MethodPost, "/api/v1/iam/devices/session", map[string]string{"device_token": "dt"})

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "dt", se.token)
	assert.JSONEq(t, `{"data":{"access_token":"jwt","access_expires_at":"2030-01-01T10:00:00Z"},"error":null}`, w.Body.String())
}

func TestStartDeviceSession_revokedIs401DeviceRevoked(t *testing.T) {
	w := do(router(&stubExchange{}, &stubSession{err: iamDomain.ErrDeviceRevoked}, 10), http.MethodPost,
		"/api/v1/iam/devices/session", map[string]string{"device_token": "dt"})

	require.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, "DEVICE_REVOKED", errorCode(t, w))
}

func TestStartDeviceSession_isRateLimited(t *testing.T) {
	r := router(&stubExchange{}, &stubSession{err: iamDomain.ErrDeviceRevoked}, 1)
	do(r, http.MethodPost, "/api/v1/iam/devices/session", map[string]string{"device_token": "dt"})
	w := do(r, http.MethodPost, "/api/v1/iam/devices/session", map[string]string{"device_token": "dt"})
	require.Equal(t, http.StatusTooManyRequests, w.Code)
}
