package devices_test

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

	gendevices "github.com/adirkuhn/commerceos/api/devices"
	appiam "github.com/adirkuhn/commerceos/application/iam"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/handlers/devices"
)

func init() { gin.SetMode(gin.TestMode) }

type stubs struct {
	authIn    appiam.CreateDeviceAuthorizationInput
	authErr   error
	listAll   bool
	listOut   []iamDomain.Device
	revokedID string
	revokeErr error
	userID    string
}

func (s *stubs) create(_ context.Context, in appiam.CreateDeviceAuthorizationInput) (*appiam.DeviceAuthorizationCode, error) {
	s.authIn = in
	if s.authErr != nil {
		return nil, s.authErr
	}
	return &appiam.DeviceAuthorizationCode{Code: "the-code", ExpiresAt: time.Date(2030, 1, 1, 0, 5, 0, 0, time.UTC)}, nil
}

type createFn func(context.Context, appiam.CreateDeviceAuthorizationInput) (*appiam.DeviceAuthorizationCode, error)

func (f createFn) Execute(ctx context.Context, in appiam.CreateDeviceAuthorizationInput) (*appiam.DeviceAuthorizationCode, error) {
	return f(ctx, in)
}

type listFn func(context.Context, bool) ([]iamDomain.Device, error)

func (f listFn) Execute(ctx context.Context, all bool) ([]iamDomain.Device, error) {
	return f(ctx, all)
}

type revokeFn func(context.Context, string) error

func (f revokeFn) Execute(ctx context.Context, id string) error { return f(ctx, id) }

type revokeUserFn func(context.Context, string) (int, error)

func (f revokeUserFn) Execute(ctx context.Context, id string) (int, error) { return f(ctx, id) }

func router(s *stubs) *gin.Engine {
	h := devices.NewHandler(
		createFn(s.create),
		listFn(func(_ context.Context, all bool) ([]iamDomain.Device, error) { s.listAll = all; return s.listOut, nil }),
		revokeFn(func(_ context.Context, id string) error { s.revokedID = id; return s.revokeErr }),
		revokeUserFn(func(_ context.Context, id string) (int, error) { s.userID = id; return 2, nil }),
	)
	r := gin.New()
	gendevices.RegisterHandlers(r.Group("/api/v1"), h)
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

func TestCreateDeviceAuthorization(t *testing.T) {
	s := &stubs{}
	w := do(router(s), http.MethodPost, "/api/v1/iam/devices/authorizations", map[string]string{"code_challenge": "ch", "device_name": "Pixel"})

	require.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, appiam.CreateDeviceAuthorizationInput{CodeChallenge: "ch", DeviceName: "Pixel"}, s.authIn)
	assert.JSONEq(t, `{"data":{"code":"the-code","expires_at":"2030-01-01T00:05:00Z"},"error":null}`, w.Body.String())
}

func TestCreateDeviceAuthorization_errors(t *testing.T) {
	cases := map[string]struct {
		err  error
		body map[string]string
		want int
		code string
	}{
		"missing fields": {nil, map[string]string{"device_name": "Pixel"}, http.StatusUnprocessableEntity, "REQUIRED_FIELDS_MISSING"},
		"bad challenge":  {iamDomain.ErrDeviceChallengeInvalid, map[string]string{"code_challenge": "x", "device_name": "P"}, http.StatusUnprocessableEntity, "DEVICE_CHALLENGE_INVALID"},
		"unknown role":   {iamDomain.ErrDeviceRoleNotAllowed, map[string]string{"code_challenge": "x", "device_name": "P"}, http.StatusForbidden, "DEVICE_ROLE_NOT_ALLOWED"},
		"no shop":        {iamDomain.ErrDeviceShopRequired, map[string]string{"code_challenge": "x", "device_name": "P"}, http.StatusForbidden, "DEVICE_SHOP_REQUIRED"},
		"not a sign-in":  {iamDomain.ErrDeviceSignInRequired, map[string]string{"code_challenge": "x", "device_name": "P"}, http.StatusForbidden, "DEVICE_SIGNIN_REQUIRED"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := do(router(&stubs{authErr: tc.err}), http.MethodPost, "/api/v1/iam/devices/authorizations", tc.body)
			require.Equal(t, tc.want, w.Code)
			assert.Contains(t, w.Body.String(), tc.code)
		})
	}
}

func TestListDevices(t *testing.T) {
	seen := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	s := &stubs{listOut: []iamDomain.Device{{ID: "d1", UserID: "u1", Name: "Pixel", CreatedAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), LastSeenAt: &seen}}}
	w := do(router(s), http.MethodGet, "/api/v1/iam/devices?all=true", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, s.listAll)
	assert.JSONEq(t, `{"data":{"items":[{"id":"d1","user_id":"u1","name":"Pixel","created_at":"2030-01-01T00:00:00Z","last_seen_at":"2030-01-02T00:00:00Z","revoked_at":null}]},"error":null}`, w.Body.String())
}

func TestRevokeDevice(t *testing.T) {
	s := &stubs{}
	w := do(router(s), http.MethodDelete, "/api/v1/iam/devices/d1", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "d1", s.revokedID)

	w = do(router(&stubs{revokeErr: iamDomain.ErrDeviceNotFound}), http.MethodDelete, "/api/v1/iam/devices/d2", nil)
	require.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "DEVICE_NOT_FOUND")
}

func TestRevokeUserDevices(t *testing.T) {
	s := &stubs{}
	w := do(router(s), http.MethodDelete, "/api/v1/iam/users/u9/devices", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "u9", s.userID)
	assert.JSONEq(t, `{"data":{"revoked":2},"error":null}`, w.Body.String())
}
