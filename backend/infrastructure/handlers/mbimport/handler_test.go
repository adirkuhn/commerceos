package mbimport_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genmb "github.com/adirkuhn/commerceos/api/mbimport"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/mbimport"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const secret = "test-secret"

type fake struct {
	job   *mbimport.Job
	token string
	err   error
}

func job() *mbimport.Job {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	j := mbimport.NewJob("t-1", mbimport.Administration{ID: "100", Name: "Example Shop B.V."}, []byte("sealed"), now)
	j.ID = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a21"
	j.Progress[0].Total, j.Progress[0].Done, j.Progress[0].Failed = 4, 3, 1
	return j
}

func (f *fake) Administrations(_ context.Context, token string) ([]mbimport.Administration, error) {
	f.token = token
	return []mbimport.Administration{{ID: "100", Name: "Example Shop B.V.", Country: "NL", Currency: "EUR"}}, f.err
}
func (f *fake) Start(_ context.Context, token, _ string) (*mbimport.Job, error) {
	f.token = token
	return f.job, f.err
}
func (f *fake) Status(context.Context) (*appmb.Status, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &appmb.Status{Job: f.job, ProblemCount: 1, Problems: []mbimport.Problem{{Step: "ledger_accounts", SourceID: "7", Message: "the record could not be read", At: f.job.CreatedAt}}}, nil
}
func (f *fake) Cancel(context.Context) (*mbimport.Job, error) { return f.job, f.err }
func (f *fake) Resume(_ context.Context, token string) (*mbimport.Job, error) {
	f.token = token
	return f.job, f.err
}

func do(t *testing.T, f *fake, method, path, body string, role middleware.Role) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	handler.Mount(g, handler.NewHandler(f))
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "u-1", TenantID: "t-1", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	contract(t, method, path, body, w)
	return w
}

func contract(t *testing.T, method, path, body string, w *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := genmb.GetSpec()
	require.NoError(t, err)
	spec.Servers = nil
	rt, err := gorillamux.NewRouter(spec)
	require.NoError(t, err)
	probe := httptest.NewRequest(method, path[len("/api/v1"):], strings.NewReader(body))
	probe.Header.Set("Content-Type", "application/json")
	route, params, err := rt.FindRoute(probe)
	if errors.Is(err, routers.ErrPathNotFound) {
		t.Fatalf("no contract for %s", path)
	}
	require.NoError(t, err)
	in := &openapi3filter.RequestValidationInput{Request: probe, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
	if w.Code < 400 {
		require.NoError(t, openapi3filter.ValidateRequest(context.Background(), in), "request breaks the contract")
	}
	out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: w.Code, Header: w.Header(),
		Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())), Options: &openapi3filter.Options{IncludeResponseStatus: true}}
	require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response breaks the contract: %d %s", w.Code, w.Body.String())
}

func TestStatus(t *testing.T) {
	w := do(t, &fake{job: job()}, http.MethodGet, "/api/v1/moneybird-import", "", middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"problem_count":1`)
	assert.NotContains(t, w.Body.String(), "sealed", "the token never leaves")

	w = do(t, &fake{err: mbimport.ErrNotFound}, http.MethodGet, "/api/v1/moneybird-import", "", middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestStart_and_administrations(t *testing.T) {
	f := &fake{job: job()}
	w := do(t, f, http.MethodPost, "/api/v1/moneybird-import/administrations", `{"token":"tok"}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "tok", f.token)

	w = do(t, f, http.MethodPost, "/api/v1/moneybird-import", `{"token":"tok","administration_id":"100"}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	for err, status := range map[error]int{mbimport.ErrRunning: http.StatusConflict, mbimport.ErrOwnerOnly: http.StatusForbidden,
		mbimport.ErrTokenRejected: http.StatusUnprocessableEntity} {
		w = do(t, &fake{err: err}, http.MethodPost, "/api/v1/moneybird-import", `{"token":"tok","administration_id":"100"}`, middleware.RoleCustomerOwner)
		assert.Equal(t, status, w.Code, err.Error())
	}
}

func TestCancel_and_resume(t *testing.T) {
	f := &fake{job: job()}
	w := do(t, f, http.MethodPost, "/api/v1/moneybird-import/cancel", "", middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = do(t, f, http.MethodPost, "/api/v1/moneybird-import/resume", `{"token":"again"}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "again", f.token)
}

func TestStaff_cannot_see_the_import(t *testing.T) {
	w := do(t, &fake{job: job()}, http.MethodGet, "/api/v1/moneybird-import", "", middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}
