package scanning_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genscanning "github.com/adirkuhn/commerceos/api/scanning"
	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/scanning"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func init() { gin.SetMode(gin.TestMode) }

type stubGeneratePairingCode struct {
	out      *iamDomain.ScannerPairingCode
	err      error
	gotInput appiam.GeneratePairingCodeInput
}

func (s *stubGeneratePairingCode) Execute(_ context.Context, in appiam.GeneratePairingCodeInput) (*iamDomain.ScannerPairingCode, error) {
	s.gotInput = in
	if s.err != nil {
		return nil, s.err
	}
	if s.out != nil {
		return s.out, nil
	}
	return &iamDomain.ScannerPairingCode{
		ID: "pairing-1", Code: "123456", Token: "opaque-token-abc", UserID: in.UserID, Role: in.Role,
		Status: iamDomain.ScannerPairingCodeStatusPending, ExpiresAt: time.Now().Add(5 * time.Minute), CreatedAt: time.Now(),
	}, nil
}

type stubGetPairingCodeStatus struct {
	out *iamDomain.ScannerPairingCode
	err error
}

func (s *stubGetPairingCodeStatus) Execute(_ context.Context, _ string) (*iamDomain.ScannerPairingCode, error) {
	return s.out, s.err
}

type stubRefreshScannerSession struct {
	out       string
	err       error
	gotUserID string
	gotTenant string
	gotRole   string
	gotKind   tenant.TokenKind
}

func (s *stubRefreshScannerSession) Execute(userID, tenantID, role string, kind tenant.TokenKind) (string, error) {
	s.gotUserID, s.gotTenant, s.gotRole, s.gotKind = userID, tenantID, role, kind
	if s.err != nil {
		return "", s.err
	}
	if s.out != "" {
		return s.out, nil
	}
	return "refreshed-token-abc", nil
}

func newTestRouter(h *scanning.Handler) *gin.Engine {
	return newTestRouterAs(h, tenant.TokenKindScanner)
}

func newTestRouterAs(h *scanning.Handler, kind tenant.TokenKind) *gin.Engine {
	r := gin.New()
	// Inject claims the way middleware.JWT would, so handler tests exercise
	// the real "read claims from gin context" path without needing a real token.
	r.Use(func(c *gin.Context) {
		c.Set("jwt_claims", &middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: middleware.RoleCustomerOwner, Kind: kind})
		c.Next()
	})
	genscanning.RegisterHandlers(r.Group("/api/v1"), h)
	return r
}

func doRequest(rg *gin.Engine, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, &bytes.Buffer{})
	w := httptest.NewRecorder()
	rg.ServeHTTP(w, req)
	return w
}

func TestGeneratePairingCodeHandler_usesCallersClaims(t *testing.T) {
	generate := &stubGeneratePairingCode{}
	h := scanning.NewHandler(generate, &stubGetPairingCodeStatus{}, &stubRefreshScannerSession{})
	w := doRequest(newTestRouter(h), http.MethodPost, "/api/v1/iam/scanner-pairing")

	require.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, "00000000-0000-4000-8000-000000000001", generate.gotInput.UserID)
	assert.Equal(t, "customer_owner", generate.gotInput.Role)
	assert.Contains(t, w.Body.String(), "123456")
	assert.Contains(t, w.Body.String(), "opaque-token-abc")
}

func TestGetPairingCodeStatusHandler_returnsStatus(t *testing.T) {
	status := &stubGetPairingCodeStatus{out: &iamDomain.ScannerPairingCode{ID: "pairing-1", Status: iamDomain.ScannerPairingCodeStatusClaimed}}
	h := scanning.NewHandler(&stubGeneratePairingCode{}, status, &stubRefreshScannerSession{})
	w := doRequest(newTestRouter(h), http.MethodGet, "/api/v1/iam/scanner-pairing/pairing-1")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "claimed")
}

func TestGetPairingCodeStatusHandler_notFound(t *testing.T) {
	status := &stubGetPairingCodeStatus{err: iamDomain.ErrPairingCodeNotFound}
	h := scanning.NewHandler(&stubGeneratePairingCode{}, status, &stubRefreshScannerSession{})
	w := doRequest(newTestRouter(h), http.MethodGet, "/api/v1/iam/scanner-pairing/missing")

	require.Equal(t, http.StatusNotFound, w.Code)
}

func TestRefreshScannerSessionHandler_usesCallersClaims(t *testing.T) {
	refresh := &stubRefreshScannerSession{}
	h := scanning.NewHandler(&stubGeneratePairingCode{}, &stubGetPairingCodeStatus{}, refresh)
	w := doRequest(newTestRouter(h), http.MethodPost, "/api/v1/iam/scanner-pairing/refresh")

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "00000000-0000-4000-8000-000000000001", refresh.gotUserID)
	assert.Equal(t, "00000000-0000-4000-8000-0000000000a1", refresh.gotTenant)
	assert.Equal(t, "customer_owner", refresh.gotRole)
	assert.Equal(t, tenant.TokenKindScanner, refresh.gotKind)
	assert.Contains(t, w.Body.String(), "refreshed-token-abc")
}

func TestRefreshScannerSessionHandler_internalError(t *testing.T) {
	refresh := &stubRefreshScannerSession{err: errors.New("sign failure")}
	h := scanning.NewHandler(&stubGeneratePairingCode{}, &stubGetPairingCodeStatus{}, refresh)
	w := doRequest(newTestRouter(h), http.MethodPost, "/api/v1/iam/scanner-pairing/refresh")

	require.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestRefreshScannerSessionHandler_anotherKindOfTokenIs403(t *testing.T) {
	refresh := &stubRefreshScannerSession{err: iamDomain.ErrScannerSessionRequired}
	h := scanning.NewHandler(&stubGeneratePairingCode{}, &stubGetPairingCodeStatus{}, refresh)
	w := doRequest(newTestRouterAs(h, ""), http.MethodPost, "/api/v1/iam/scanner-pairing/refresh")

	require.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "SCANNER_SESSION_REQUIRED")
	assert.Equal(t, tenant.TokenKind(""), refresh.gotKind)
}
