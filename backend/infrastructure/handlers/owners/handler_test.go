package owners_test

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

	genowners "github.com/adirkuhn/commerceos/api/owners"
	appowners "github.com/adirkuhn/commerceos/application/owners"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/owners"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const (
	secret = "test-secret"
	annaID = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a21"
	boID   = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a22"
	yearID = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a23"
	capID  = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a24"
	depID  = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a25"
	wdID   = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a26"
)

type fake struct {
	form    owners.LegalForm
	setForm owners.LegalForm
	draft   owners.Draft
	change  owners.Change
	shares  []owners.Share
	split   appowners.YearSplit
	err     error
}

var anna = owners.Partner{ID: annaID, Number: 1, Name: "Anna", CapitalAccountID: capID, DepositsAccountID: depID, WithdrawalsAccountID: wdID}

func (f *fake) LegalForm(context.Context) (owners.LegalForm, error) { return f.form, f.err }
func (f *fake) SetLegalForm(_ context.Context, l owners.LegalForm) error {
	f.setForm = l
	if f.err == nil {
		f.form = l
	}
	return f.err
}
func (f *fake) Partners(context.Context) ([]owners.Partner, error) {
	return []owners.Partner{anna}, f.err
}
func (f *fake) Partner(context.Context, string) (owners.Partner, error) { return anna, f.err }
func (f *fake) ArchivePartner(context.Context, string) (owners.Partner, error) {
	p := anna
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	p.ArchivedAt = &at
	return p, f.err
}
func (f *fake) CreatePartner(_ context.Context, d owners.Draft) (owners.Partner, error) {
	f.draft = d
	return anna, f.err
}
func (f *fake) UpdatePartner(_ context.Context, _ string, c owners.Change) (owners.Partner, error) {
	f.change = c
	return anna, f.err
}
func (f *fake) Split(context.Context, string) (appowners.YearSplit, error) { return f.split, f.err }
func (f *fake) SetSplit(_ context.Context, _ string, sh []owners.Share) (appowners.YearSplit, error) {
	f.shares = sh
	return f.split, f.err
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
	if role != "" {
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: role,
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		contract(t, method, path, body, w)
	}
	return w
}

// contract checks the request and response against api/owners.
func contract(t *testing.T, method, path, body string, w *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := genowners.GetSpec()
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

func day(s string) *time.Time {
	d, _ := time.Parse(time.DateOnly, s)
	return &d
}

func TestLegalForm(t *testing.T) {
	f := &fake{form: owners.VOF}
	w := do(t, f, http.MethodGet, "/api/v1/legal-form", "", middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"legal_form":"vof","splits_profit":true,"max_partners":5}}`, w.Body.String())

	w = do(t, f, http.MethodPut, "/api/v1/legal-form", `{"legal_form":"bv"}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, owners.BV, f.setForm)
	assert.JSONEq(t, `{"data":{"legal_form":"bv","splits_profit":false,"max_partners":0}}`, w.Body.String())

	assert.Equal(t, http.StatusUnauthorized, do(t, f, http.MethodGet, "/api/v1/legal-form", "", "").Code)
	assert.Equal(t, http.StatusBadRequest, do(t, f, http.MethodPut, "/api/v1/legal-form", `{`, middleware.RoleCustomerOwner).Code)
	f.err = owners.ErrLegalFormInvalid
	assert.Equal(t, http.StatusUnprocessableEntity, do(t, f, http.MethodPut, "/api/v1/legal-form", `{"legal_form":"vof"}`, middleware.RoleCustomerOwner).Code)
}

func TestPartners(t *testing.T) {
	f := &fake{}
	w := do(t, f, http.MethodGet, "/api/v1/partners", "", middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"capital_account_id":"`+capID+`"`)

	w = do(t, f, http.MethodPost, "/api/v1/partners", `{"name":"Anna","joined_on":"2024-01-01"}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, owners.Draft{Name: "Anna", JoinedOn: day("2024-01-01")}, f.draft)

	w = do(t, f, http.MethodGet, "/api/v1/partners/"+annaID, "", middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)

	w = do(t, f, http.MethodPut, "/api/v1/partners/"+annaID, `{"name":"Anna V.","joined_on":null,"left_on":"2026-01-31"}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code)
	name := "Anna V."
	assert.Equal(t, owners.Change{Name: &name, ClearJoinedOn: true, LeftOn: day("2026-01-31")}, f.change)

	w = do(t, f, http.MethodPost, "/api/v1/partners/"+annaID+"/archive", "", middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"archived_at":"2026-01-02T03:04:05Z"`)
}

func TestPartners_errors(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"not found":     {owners.ErrPartnerNotFound, http.StatusNotFound},
		"no partners":   {owners.ErrNoPartners, http.StatusUnprocessableEntity},
		"too many":      {owners.ErrTooManyPartners, http.StatusUnprocessableEntity},
		"something bad": {errors.New("db down"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			w := do(t, &fake{err: tc.err}, http.MethodPost, "/api/v1/partners", `{"name":"Anna"}`, middleware.RoleCustomerOwner)
			assert.Equal(t, tc.want, w.Code)
		})
	}
	assert.Equal(t, http.StatusBadRequest, do(t, &fake{}, http.MethodPost, "/api/v1/partners", `{"name":3}`, middleware.RoleCustomerOwner).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, &fake{}, http.MethodPut, "/api/v1/partners/"+annaID, `{`, middleware.RoleCustomerOwner).Code)
	assert.Equal(t, http.StatusNotFound, do(t, &fake{err: owners.ErrPartnerNotFound}, http.MethodGet, "/api/v1/partners/"+annaID, "", middleware.RoleCustomerOwner).Code)
}

func TestProfitSplit(t *testing.T) {
	split := appowners.YearSplit{
		Year: periods.Year{ID: yearID, Start: *day("2025-01-01"), End: *day("2025-12-31")}, Form: owners.VOF, Set: true,
		Partners: []owners.Partner{anna}, CapitalAtStart: map[string]int64{annaID: 1000},
		Split:       owners.Split{YearID: yearID, Shares: []owners.Share{{PartnerID: annaID, LabourFeeMinor: 500, ShareBasisPoints: 10000}}},
		ResultMinor: 9000, Allocations: []owners.Allocation{{PartnerID: annaID, LabourFeeMinor: 500, ShareMinor: 8500, TotalMinor: 9000}},
	}
	f := &fake{split: split}
	w := do(t, f, http.MethodGet, "/api/v1/financial-years/"+yearID+"/profit-split", "", middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":{"year_id":"`+yearID+`","start_date":"2025-01-01","end_date":"2025-12-31","closed":false,"legal_form":"vof",
		"set":true,"problem":null,"result_minor":9000,
		"partners":[{"partner_id":"`+annaID+`","name":"Anna","capital_at_start_minor":1000}],
		"shares":[{"partner_id":"`+annaID+`","labour_fee_minor":500,"interest_basis_points":0,"share_basis_points":10000}],
		"allocations":[{"partner_id":"`+annaID+`","labour_fee_minor":500,"interest_minor":0,"share_minor":8500,"total_minor":9000}]}}`, w.Body.String())

	body := `{"shares":[{"partner_id":"` + annaID + `","labour_fee_minor":500,"interest_basis_points":250,"share_basis_points":10000}]}`
	w = do(t, f, http.MethodPut, "/api/v1/financial-years/"+yearID+"/profit-split", body, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []owners.Share{{PartnerID: annaID, LabourFeeMinor: 500, InterestBasisPoints: 250, ShareBasisPoints: 10000}}, f.shares)

	f.split.Problem, f.split.Allocations = owners.ErrSplitMissing, nil
	w = do(t, f, http.MethodGet, "/api/v1/financial-years/"+yearID+"/profit-split", "", middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"problem":{"code":"OWNERS_SPLIT_MISSING"`)
}

func TestProfitSplit_errors(t *testing.T) {
	path := "/api/v1/financial-years/" + yearID + "/profit-split"
	body := `{"shares":[]}`
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"year":      {periods.ErrYearNotFound, http.StatusNotFound},
		"closed":    {owners.ErrYearClosed, http.StatusConflict},
		"not whole": {owners.ErrSplitNotWhole, http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, do(t, &fake{err: tc.err}, http.MethodPut, path, body, middleware.RoleCustomerOwner).Code)
		})
	}
	assert.Equal(t, http.StatusBadRequest, do(t, &fake{}, http.MethodPut, path, `{"shares":"x"}`, middleware.RoleCustomerOwner).Code)
}

func TestReadOnlyUserCannotChange(t *testing.T) {
	w := do(t, &fake{}, http.MethodPost, "/api/v1/partners", `{"name":"Anna"}`, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}
