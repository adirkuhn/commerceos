package devices_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	gendevices "github.com/adirkuhn/commerceos/api/devices"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/devices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type memAuths struct {
	created []iamDomain.DeviceAuthorization
}

func (m *memAuths) Create(_ context.Context, a *iamDomain.DeviceAuthorization) error {
	a.ID = "auth-1"
	m.created = append(m.created, *a)
	return nil
}
func (m *memAuths) DeleteExpired(context.Context, string, time.Time) error { return nil }
func (m *memAuths) FindByCodeHashForUpdate(context.Context, string) (*iamDomain.DeviceAuthorization, error) {
	return nil, nil
}
func (m *memAuths) MarkUsed(context.Context, string, time.Time) error { return nil }

const gateSecret = "gate-secret"

// gateRouter is POST /iam/devices/authorizations behind the real JWT
// middleware and the real use case.
func gateRouter(t *testing.T, auths *memAuths) *gin.Engine {
	t.Helper()
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	h := devices.NewHandler(appiam.NewCreateDeviceAuthorizationUseCase(db, auths, &eventrecordtest.Outbox{}), nil, nil, nil)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(gateSecret)))
	gendevices.RegisterHandlers(g, h)
	return r
}

func signed(t *testing.T, role tenant.Role, tenantID string, kind tenant.TokenKind) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{
		UserID: "4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03", TenantID: tenantID, Role: role, Kind: kind,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString([]byte(gateSecret))
	require.NoError(t, err)
	return tok
}

func postAuthorization(r *gin.Engine, token string) *httptest.ResponseRecorder {
	body := `{"code_challenge":"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM","device_name":"Pixel"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/iam/devices/authorizations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCreateDeviceAuthorization_onlyAPersonalSignIn(t *testing.T) {
	scannerTok, err := appiam.NewRefreshScannerSessionUseCase([]byte(gateSecret)).
		Execute("4f8c2a6e-9b1d-4e3a-8c7f-2d5b6a9e1f03", "7a1e1c1e-0000-4000-8000-000000000001", "customer_owner", tenant.TokenKindScanner)
	require.NoError(t, err)
	tenantID := "7a1e1c1e-0000-4000-8000-000000000001"
	cases := map[string]struct {
		token string
		want  int
		code  string
	}{
		"lm2 sign-in":          {signed(t, tenant.RoleCustomerUser, tenantID, ""), http.StatusCreated, ""},
		"scanner session":      {scannerTok, http.StatusForbidden, "DEVICE_SIGNIN_REQUIRED"},
		"phone session":        {signed(t, tenant.RoleCustomerOwner, tenantID, tenant.TokenKindDevice), http.StatusForbidden, "DEVICE_SIGNIN_REQUIRED"},
		"unknown kind":         {signed(t, tenant.RoleCustomerOwner, tenantID, "foo"), http.StatusForbidden, "DEVICE_SIGNIN_REQUIRED"},
		"super admin, no shop": {signed(t, tenant.RoleSuperAdmin, "", ""), http.StatusForbidden, "DEVICE_SHOP_REQUIRED"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := postAuthorization(gateRouter(t, &memAuths{}), tc.token)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), tc.code)
		})
	}
}

func TestCreateDeviceAuthorization_aSuperAdminsPhoneIsTheShopsOwner(t *testing.T) {
	auths := &memAuths{}
	w := postAuthorization(gateRouter(t, auths), signed(t, tenant.RoleSuperAdmin, "7a1e1c1e-0000-4000-8000-000000000001", ""))

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.Len(t, auths.created, 1)
	assert.Equal(t, "customer_owner", auths.created[0].Role)
	assert.Equal(t, "7a1e1c1e-0000-4000-8000-000000000001", auths.created[0].TenantID)
}
