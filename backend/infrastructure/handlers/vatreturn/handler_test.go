package vatreturn_test

import (
	"bytes"
	"context"
	"encoding/json"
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

	genvat "github.com/adirkuhn/commerceos/api/vatreturn"
	appvat "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/vatreturn"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const (
	secret = "s"
	q1     = "11111111-1111-4111-8111-111111111111"
	codeID = "22222222-2222-4222-8222-222222222222"
)

func day(s string) time.Time {
	t, _ := time.Parse(time.DateOnly, s)
	return t
}

var boxes = vatreturn.Whole{vatreturn.Box1a: {Turnover: 1000, VAT: 210}, vatreturn.Box5b: {VAT: 43}}

func detail(filed bool) appvat.Detail {
	p := vatreturn.Period{ID: q1, Start: day("2026-01-01"), End: day("2026-03-31")}
	d := appvat.Detail{Summary: appvat.Summary{Period: p, Status: appvat.Due, Boxes: boxes}, Now: boxes}
	if filed {
		d.Period.Filed = &vatreturn.Filing{FiledAt: day("2026-04-20"), FiledBy: "u-1", Boxes: boxes}
		d.Status = appvat.Filed
		d.CanFile = vatreturn.ErrAlreadyFiled
		d.Correction = &appvat.Correction{Boxes: vatreturn.Whole{vatreturn.Box1a: {Turnover: 5000, VAT: 1050}}, Entries: 2, NeedsSuppletie: true}
		d.Changed = true
		d.Period.Corrects = []vatreturn.Filing{{ID: "c1", FiledAt: day("2026-05-02"), Boxes: boxes}}
	}
	return d
}

type fake struct {
	err       error
	filed     string
	lines     vatreturn.LineQuery
	rate      int
	ossFiled  time.Time
	registers []bool
	elsewhere string
}

// summary is a filed period as the list has it: changed, its correction
// left to the period's page.
func summary() appvat.Summary {
	s := detail(true).Summary
	s.Correction = nil
	return s
}

func (f *fake) Returns(context.Context) ([]appvat.Summary, error) {
	return []appvat.Summary{summary()}, f.err
}
func (f *fake) FileElsewhere(_ context.Context, through string) ([]appvat.Summary, error) {
	f.elsewhere = through
	s := summary()
	s.Period.Filed.Elsewhere = true
	return []appvat.Summary{s}, f.err
}
func (f *fake) Return(context.Context, string) (appvat.Detail, error) { return detail(false), f.err }
func (f *fake) File(_ context.Context, id string) (appvat.Detail, error) {
	f.filed = id
	return detail(true), f.err
}
func (f *fake) FileCorrection(context.Context, string) (appvat.Detail, error) {
	return detail(true), f.err
}
func (f *fake) BoxLines(_ context.Context, _ string, q vatreturn.LineQuery) (vatreturn.LinePage, error) {
	f.lines = q
	return vatreturn.LinePage{Total: 61, Cancelled: 4, Lines: []vatreturn.Line{{EntryID: "e1", EntryDate: day("2026-02-01"), Description: "2026-0001", SourceType: "invoice", SourceID: "i1",
		AccountCode: "8000", AccountName: "Sales", VATCodeName: "21% VAT", Side: vatreturn.Base, AmountMinor: -10000}}}, f.err
}
func (f *fake) ICP(context.Context, string) (appvat.ICPListing, error) {
	return appvat.ICPListing{Period: detail(false).Period,
		Lines:   []vatreturn.ICPLine{{Country: "DE", VATNumber: "DE123456789", Goods: 500}, {Country: "BE", VATNumber: "BE0123456789", Goods: 10}},
		Missing: []vatreturn.ICPMissing{{EntryID: "e2", Description: "2026-0002", AmountMinor: 100}},
		Checks:  map[string]lookups.VATCheck{"DE123456789": {VATNumber: "DE123456789", Valid: true, CheckedAt: day("2026-04-02")}}}, f.err
}
func (f *fake) oss() appvat.OSSOverview {
	q := appvat.OSSQuarter{Start: day("2026-01-01"), End: day("2026-03-31"), Over: true,
		Lines: []vatreturn.OSSLine{{Country: "DE", RateBasisPoints: 1900, BaseMinor: 10000, VATMinor: 1900}}}
	return appvat.OSSOverview{Home: "NL", Registered: true, Active: true, ThisYear: vatreturn.ThresholdOf(2026, 900_000),
		LastYear: vatreturn.ThresholdOf(2025, 0), Rates: []vat.Code{{ID: codeID, Key: "oss_de_standard", Name: "DE 19%", Country: "DE", RateBasisPoints: 1900}},
		Quarters: []appvat.OSSQuarter{q}}
}
func (f *fake) OSS(context.Context) (appvat.OSSOverview, error) { return f.oss(), f.err }
func (f *fake) SetOSSRegistered(_ context.Context, on bool) (appvat.OSSOverview, error) {
	f.registers = append(f.registers, on)
	return f.oss(), f.err
}
func (f *fake) SetOSSRate(_ context.Context, id string, rate int) (vat.Code, error) {
	f.rate = rate
	return vat.Code{ID: id, Key: "oss_de_standard", Name: "DE 20%", Country: "DE", RateBasisPoints: rate}, f.err
}
func (f *fake) FileOSS(_ context.Context, start time.Time) (appvat.OSSQuarter, error) {
	f.ossFiled = start
	at := day("2026-04-10")
	return appvat.OSSQuarter{Start: start, End: start.AddDate(0, 3, -1), Over: true, Lines: []vatreturn.OSSLine{},
		Filed: &vatreturn.OSSFiling{FiledAt: at}}, f.err
}

// router checks requests against the API contract first, as the server does.
func router(t *testing.T, f *fake) *gin.Engine {
	t.Helper()
	spec, err := genvat.GetSpec()
	require.NoError(t, err)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)), middleware.OpenAPIValidator(spec))
	handler.Mount(g, handler.NewHandler(f))
	return r
}

func do(t *testing.T, f *fake, method, path string, body any, role middleware.Role) *httptest.ResponseRecorder {
	t.Helper()
	var buf []byte
	if body != nil {
		var err error
		buf, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(buf))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	router(t, f).ServeHTTP(w, req)
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		contract(t, method, path, buf, w)
	}
	return w
}

func contract(t *testing.T, method, path string, body []byte, w *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := genvat.GetSpec()
	require.NoError(t, err)
	spec.Servers = nil
	rt, err := gorillamux.NewRouter(spec)
	require.NoError(t, err)
	probe := httptest.NewRequest(method, path[len("/api/v1"):], bytes.NewReader(body))
	if body != nil {
		probe.Header.Set("Content-Type", "application/json")
	}
	route, params, err := rt.FindRoute(probe)
	if errors.Is(err, routers.ErrPathNotFound) {
		t.Fatalf("no contract for %s %s", method, path)
	}
	require.NoError(t, err)
	in := &openapi3filter.RequestValidationInput{Request: probe, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, ExcludeRequestBody: true}}
	out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: w.Code, Header: w.Header(),
		Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())), Options: &openapi3filter.Options{IncludeResponseStatus: true}}
	require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response breaks the contract: %d %s", w.Code, w.Body.String())
}

func code(t *testing.T, w *httptest.ResponseRecorder) string {
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	return body.Error.Code
}

func TestListAndGet(t *testing.T) {
	f := &fake{}
	w := do(t, f, http.MethodGet, "/api/v1/vat-returns", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"changed_since_filed":true`)
	assert.NotContains(t, w.Body.String(), `"correction"`, "the list leaves the correction to the period's page")
	assert.Contains(t, w.Body.String(), `"payable":167`)

	w = do(t, f, http.MethodGet, "/api/v1/vat-returns/"+q1, nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"can_file":true`)
	assert.Contains(t, w.Body.String(), `"changed_since_filed":false`)
}

// A filed period's page carries its pending correction and the flag.
func TestFiledReturn_has_its_correction(t *testing.T) {
	f := &fake{}
	w := do(t, f, http.MethodPost, "/api/v1/vat-returns/"+q1+"/file", nil, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"changed_since_filed":true`)
	assert.Contains(t, w.Body.String(), `"needs_suppletie":true`)
}

func TestFile_owner_and_admin_only(t *testing.T) {
	f := &fake{}
	w := do(t, f, http.MethodPost, "/api/v1/vat-returns/"+q1+"/file", nil, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = do(t, f, http.MethodPost, "/api/v1/vat-returns/"+q1+"/file", nil, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, q1, f.filed)
	assert.Contains(t, w.Body.String(), `"blocked_code":"VAT_RETURN_ALREADY_FILED"`)
	assert.Contains(t, w.Body.String(), `"corrections":[{`)
}

func TestFileElsewhere(t *testing.T) {
	const path = "/api/v1/vat-returns/filed-elsewhere"
	body := map[string]any{"through_period_id": q1}
	f := &fake{}
	w := do(t, f, http.MethodPost, path, body, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusForbidden, w.Code, "readers cannot")
	assert.Empty(t, f.elsewhere)

	w = do(t, f, http.MethodPost, path, body, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, q1, f.elsewhere)
	assert.Contains(t, w.Body.String(), `"filed_elsewhere":true`)

	w = do(t, &fake{err: appvat.ErrOwnerOnly}, http.MethodPost, path, body, middleware.RoleCustomerAdmin)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "VAT_RETURN_OWNER_ONLY", code(t, w))

	for _, err := range []error{vatreturn.ErrPeriodNotOver, vatreturn.ErrAlreadyFiled} {
		w = do(t, &fake{err: err}, http.MethodPost, path, body, middleware.RoleCustomerOwner)
		assert.Equal(t, http.StatusConflict, w.Code)
	}
	w = do(t, &fake{err: vatreturn.ErrPeriodNotFound}, http.MethodPost, path, body, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusNotFound, w.Code)

	w = do(t, &fake{}, http.MethodPost, path, map[string]any{"through_period_id": "not-a-uuid"}, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = do(t, &fake{}, http.MethodPost, path, map[string]any{}, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestList_says_filed_elsewhere(t *testing.T) {
	w := do(t, &fake{}, http.MethodGet, "/api/v1/vat-returns", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"filed_elsewhere":false`)
}

func TestFile_conflicts(t *testing.T) {
	for _, err := range []error{vatreturn.ErrPeriodNotOver, vatreturn.ErrEarlierOpen, vatreturn.ErrAlreadyFiled} {
		w := do(t, &fake{err: err}, http.MethodPost, "/api/v1/vat-returns/"+q1+"/file", nil, middleware.RoleCustomerOwner)
		assert.Equal(t, http.StatusConflict, w.Code)
	}
	w := do(t, &fake{err: vatreturn.ErrNothingToCorrect}, http.MethodPost, "/api/v1/vat-returns/"+q1+"/correction", nil, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, "VAT_CORRECTION_EMPTY", code(t, w))
	w = do(t, &fake{err: vatreturn.ErrPeriodNotFound}, http.MethodGet, "/api/v1/vat-returns/"+q1, nil, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestBoxLines(t *testing.T) {
	f := &fake{}
	w := do(t, f, http.MethodGet, "/api/v1/vat-returns/"+q1+"/boxes/1a/lines", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, vatreturn.LineQuery{Box: vatreturn.Box1a, Page: 1, PerPage: 50}, f.lines, "cancelled lines are left out unless asked for")
	assert.Contains(t, w.Body.String(), `"meta":{"cancelled":4,"page":1,"per_page":50,"total":61}`)

	w = do(t, f, http.MethodGet, "/api/v1/vat-returns/"+q1+"/boxes/1a/lines?correction=true&include_cancelled=true&page=3&per_page=20", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, vatreturn.LineQuery{Box: vatreturn.Box1a, Correction: true, IncludeCancelled: true, Page: 3, PerPage: 20}, f.lines)

	for _, bad := range []string{"page=0", "per_page=0", "per_page=201"} {
		w = do(t, f, http.MethodGet, "/api/v1/vat-returns/"+q1+"/boxes/1a/lines?"+bad, nil, middleware.RoleCustomerUser)
		assert.Equal(t, http.StatusBadRequest, w.Code, bad)
	}
	w = do(t, &fake{err: vatreturn.ErrPeriodNotFound}, http.MethodGet, "/api/v1/vat-returns/"+q1+"/boxes/1a/lines", nil, middleware.RoleCustomerUser)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestExports(t *testing.T) {
	f := &fake{}
	w := do(t, f, http.MethodGet, "/api/v1/vat-returns/"+q1+"/export?format=csv&lang=en", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Disposition"), "vat-return-2026-01-01-2026-03-31.csv")
	assert.Contains(t, w.Body.String(), "1a,Supplies/services taxed at the standard rate,1000,210")
	assert.Contains(t, w.Body.String(), "5g,Total to pay / to reclaim,,167")

	w = do(t, f, http.MethodGet, "/api/v1/vat-returns/"+q1+"/export", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, strings.HasPrefix(w.Body.String(), "%PDF"))

	w = do(t, f, http.MethodGet, "/api/v1/vat-returns/"+q1+"/icp/export", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "country,vat_number,goods,services\nDE,DE123456789,500,0\nBE,BE0123456789,10,0\n", w.Body.String())

	w = do(t, f, http.MethodGet, "/api/v1/oss/returns/2026-01-01/export", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "country,rate_percent,taxable_amount,vat_amount\nDE,19,100.00,19.00\n", w.Body.String())
}

func TestICP(t *testing.T) {
	w := do(t, &fake{}, http.MethodGet, "/api/v1/vat-returns/"+q1+"/icp", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"missing":[{`)
	assert.Contains(t, w.Body.String(), `"vat_check":{"checked_at":"2026-04-02T00:00:00Z","valid":true}`)
	assert.Contains(t, w.Body.String(), `"vat_check":null`, "a number never checked")
}

func TestOSS(t *testing.T) {
	f := &fake{}
	w := do(t, f, http.MethodGet, "/api/v1/oss", nil, middleware.RoleCustomerUser)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"tier":"standard"`)
	assert.Contains(t, w.Body.String(), `"status":"near"`)

	w = do(t, f, http.MethodPut, "/api/v1/oss/registration", map[string]any{"registered": false}, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []bool{false}, f.registers)

	w = do(t, f, http.MethodPut, "/api/v1/oss/rates/"+codeID, map[string]any{"rate_basis_points": 2000}, middleware.RoleCustomerAdmin)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 2000, f.rate)

	w = do(t, f, http.MethodPost, "/api/v1/oss/returns/2026-01-01/file", nil, middleware.RoleCustomerOwner)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, day("2026-01-01"), f.ossFiled)

	w = do(t, &fake{err: vatreturn.ErrInvalidQuarter}, http.MethodPost, "/api/v1/oss/returns/2026-02-01/file", nil, middleware.RoleCustomerOwner)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "OSS_INVALID_QUARTER", code(t, w))
}
