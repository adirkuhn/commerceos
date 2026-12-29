package incometax_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

	genincometax "github.com/adirkuhn/commerceos/api/incometax"
	appincometax "github.com/adirkuhn/commerceos/application/incometax"
	"github.com/adirkuhn/commerceos/domain/incometax"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/owners"
	"github.com/adirkuhn/commerceos/domain/periods"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/incometax"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const (
	secret  = "test-secret"
	annaID  = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a21"
	boID    = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a22"
	yearID  = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a23"
	capID   = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a24"
	depID   = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a25"
	wdID    = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a26"
	bankID  = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a27"
	salesID = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a28"
)

type fake struct {
	report    appincometax.Report
	yearID    string
	partnerID string
	set       []incometax.Correction
	params    *incometax.Params
	paramsSet bool
	excluded  []string
	facts     incometax.Facts
	err       error
}

func (f *fake) SetParams(_ context.Context, yearID string, p *incometax.Params) (appincometax.Report, error) {
	f.yearID, f.params, f.paramsSet = yearID, p, true
	return f.report, f.err
}

func (f *fake) SetKIAExcluded(_ context.Context, yearID string, ids []string) (appincometax.Report, error) {
	f.yearID, f.excluded = yearID, ids
	return f.report, f.err
}

func (f *fake) SetFacts(_ context.Context, yearID, partnerID string, x incometax.Facts) (appincometax.Report, error) {
	f.yearID, f.partnerID, f.facts = yearID, partnerID, x
	return f.report, f.err
}

var anna = owners.Partner{ID: annaID, Number: 1, Name: "Anna", CapitalAccountID: capID, DepositsAccountID: depID, WithdrawalsAccountID: wdID}

func (f *fake) IncomeTax(_ context.Context, yearID string) (appincometax.Report, error) {
	f.yearID = yearID
	return f.report, f.err
}

func (f *fake) SetCorrections(_ context.Context, yearID, partnerID string, cs []incometax.Correction) (appincometax.Report, error) {
	f.yearID, f.partnerID, f.set = yearID, partnerID, cs
	return f.report, f.err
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

// contract checks the request and response against api/incometax.
func contract(t *testing.T, method, path, body string, w *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := genincometax.GetSpec()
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

func sample() appincometax.Report {
	params, _ := incometax.BuiltIn(2025)
	y := periods.Year{ID: yearID, Start: *day("2025-01-01"), End: *day("2025-12-31")}
	chart := []ledger.Account{
		{ID: bankID, Code: "1100", Name: "Bank", Type: ledger.LiquidAssets, Taxonomy: "BLimBanRba"},
		{ID: capID, Code: "0510", Name: "Kapitaal Anna", Type: ledger.Equity, Taxonomy: "BEivKapOnd"},
		{ID: salesID, Code: "8000", Name: "Sales", Type: ledger.Revenue},
	}
	return appincometax.Report{
		Year: y, Form: owners.VOF,
		Balance: incometax.NewBalance(chart, map[string]int64{bankID: 100, capID: -100}, map[string]int64{bankID: 1100, capID: -100, salesID: -1000}),
		Results: incometax.NewResults(chart, map[string]int64{salesID: -1000, bankID: 1000}),
		Partners: []appincometax.PartnerTax{{Partner: anna, Allocation: owners.Allocation{PartnerID: annaID, ShareMinor: 1000, TotalMinor: 1000},
			Corrections: []incometax.Correction{{Description: "Fines", AmountMinor: 50}}, CorrectionsMinor: 50, ProfitMinor: 1050,
			Capital: incometax.NewCapital(100, 1000, incometax.Movements{}), Facts: incometax.Facts{MeetsHours: true},
			Deductions: incometax.NewDeductions(params, 1050, 200, incometax.Facts{MeetsHours: true})}},
		Params: params, ParamsSource: appincometax.ParamsBuiltIn,
		KIA: incometax.KIAInvestments(params, []incometax.Investment{{AssetID: capID, Name: "Laptop", CostMinor: 400000}, {AssetID: depID, Name: "Mouse", CostMinor: 10}}, nil),
	}
}

func TestGetIncomeTax(t *testing.T) {
	f := &fake{report: sample()}
	w := do(t, f, http.MethodGet, "/api/v1/financial-years/"+yearID+"/income-tax", "", middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, yearID, f.yearID)
	body := w.Body.String()
	for _, want := range []string{`"key":"cash"`, `"key":"turnover"`, `"by_type":true`, `"profit_minor":1050`, `"end_minor":1100`,
		`"unclosed_result_end_minor":1000`, `"split_problem":null`, `"description":"Fines"`,
		`"source":"built_in"`, `"self_employed_minor":247000`, `"not_counted":"below_minimum"`, `"not_counted":null`,
		`"deduction_minor":112000`, `"meets_hours":true`, `"kia_minor":200`, `"taxable_minor":`} {
		assert.Contains(t, body, want)
	}
}

func TestGetIncomeTax_split_problem(t *testing.T) {
	r := sample()
	r.SplitProblem = fmt.Errorf("split: %w", owners.ErrSplitMissing)
	w := do(t, &fake{report: r}, http.MethodGet, "/api/v1/financial-years/"+yearID+"/income-tax", "", middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"OWNERS_SPLIT_MISSING"`)
}

func TestGetIncomeTax_errors(t *testing.T) {
	path := "/api/v1/financial-years/" + yearID + "/income-tax"
	w := do(t, &fake{err: periods.ErrYearNotFound}, http.MethodGet, path, "", middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = do(t, &fake{err: errors.New("db down")}, http.MethodGet, path, "", middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "db down")
	w = do(t, &fake{}, http.MethodGet, path, "", "")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	w = do(t, &fake{}, http.MethodGet, path, "", middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code, "a partner's figures are personal: no read for a user")
}

func TestSetIncomeTaxCorrections(t *testing.T) {
	f := &fake{report: sample()}
	path := "/api/v1/financial-years/" + yearID + "/income-tax/partners/" + annaID + "/corrections"
	w := do(t, f, http.MethodPut, path, `{"corrections":[{"description":"Fines","amount_minor":50},{"description":"Car","amount_minor":-20}]}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, annaID, f.partnerID)
	assert.Equal(t, []incometax.Correction{{Description: "Fines", AmountMinor: 50}, {Description: "Car", AmountMinor: -20}}, f.set)
}

func TestSetIncomeTaxCorrections_errors(t *testing.T) {
	path := "/api/v1/financial-years/" + yearID + "/income-tax/partners/" + annaID + "/corrections"
	w := do(t, &fake{}, http.MethodPut, path, `{`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = do(t, &fake{err: owners.ErrPartnerNotFound}, http.MethodPut, path, `{"corrections":[]}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = do(t, &fake{err: incometax.ErrCorrectionAmount}, http.MethodPut, path, `{"corrections":[{"description":"x","amount_minor":0}]}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "INCOMETAX_CORRECTION_AMOUNT")
	w = do(t, &fake{}, http.MethodPut, path, `{"corrections":[]}`, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

const paramsBody = `{"params":{"self_employed_minor":100,"starter_minor":0,"sme_exemption_basis_points":1270,"hours_criterion":1225,
"kia_min_asset_minor":45000,"sources":["https://example.org"],"kia":{"floor_minor":290000,"rate_basis_points":2800,"rate_to_minor":7060200,
"fixed_minor":1976900,"fixed_to_minor":13074400,"phase_out_basis_points":756,"end_minor":39223000}}}`

func TestSetIncomeTaxParams(t *testing.T) {
	path := "/api/v1/financial-years/" + yearID + "/income-tax/params"
	f := &fake{report: sample()}
	w := do(t, f, http.MethodPut, path, paramsBody, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, f.params)
	assert.Equal(t, int64(100), f.params.SelfEmployedMinor)
	assert.Equal(t, int64(1976900), f.params.KIA.FixedMinor)
	assert.Equal(t, []string{"https://example.org"}, f.params.Sources)

	f = &fake{report: sample()}
	w = do(t, f, http.MethodPut, path, `{"params":null}`, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, f.paramsSet)
	assert.Nil(t, f.params, "null goes back to the app's")

	w = do(t, &fake{err: incometax.ErrParams}, http.MethodPut, path, paramsBody, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "INCOMETAX_PARAMS_INVALID")
	w = do(t, &fake{}, http.MethodPut, path, `{`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = do(t, &fake{err: periods.ErrYearNotFound}, http.MethodPut, path, `{"params":null}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = do(t, &fake{}, http.MethodPut, path, `{"params":null}`, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = do(t, &fake{}, http.MethodPut, path, `{"params":null}`, "")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestSetIncomeTaxKIA(t *testing.T) {
	path := "/api/v1/financial-years/" + yearID + "/income-tax/kia"
	f := &fake{report: sample()}
	w := do(t, f, http.MethodPut, path, `{"excluded_asset_ids":["`+capID+`"]}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{capID}, f.excluded)

	w = do(t, &fake{err: incometax.ErrKIAAssetNotOfYear}, http.MethodPut, path, `{"excluded_asset_ids":["`+capID+`"]}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	w = do(t, &fake{}, http.MethodPut, path, `{`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = do(t, &fake{}, http.MethodPut, path, `{"excluded_asset_ids":[]}`, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestSetIncomeTaxPartnerFacts(t *testing.T) {
	path := "/api/v1/financial-years/" + yearID + "/income-tax/partners/" + annaID + "/facts"
	f := &fake{report: sample()}
	w := do(t, f, http.MethodPut, path, `{"meets_hours":true,"starter":true}`, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, annaID, f.partnerID)
	assert.Equal(t, incometax.Facts{MeetsHours: true, Starter: true}, f.facts)

	w = do(t, &fake{err: owners.ErrPartnerNotFound}, http.MethodPut, path, `{"meets_hours":true,"starter":false}`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = do(t, &fake{}, http.MethodPut, path, `{`, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = do(t, &fake{}, http.MethodPut, path, `{"meets_hours":true,"starter":false}`, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
}
