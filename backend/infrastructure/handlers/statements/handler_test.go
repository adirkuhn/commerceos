package statements_test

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

	genstatements "github.com/adirkuhn/commerceos/api/statements"
	appstatements "github.com/adirkuhn/commerceos/application/statements"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/statements"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/statements"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const secret = "test-secret"

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

const acc = "6f1c3b8e-0000-4000-8000-000000000001"

type fake struct {
	dates  []time.Time
	ranges []statements.Range
	side   appstatements.Side
	lang   string
	err    error
}

func section(t ledger.Type, cols int, v int64) statements.Section {
	amts := make([]int64, cols)
	for i := range amts {
		amts[i] = v
	}
	return statements.Section{Type: t, Totals: amts, Groups: []statements.Group{{Heading: statements.Heading{Code: "BLim", Name: "Liquide middelen"}, Totals: amts,
		Rows: []statements.Row{{AccountID: acc, Code: "1100", Name: "Bank", Amounts: amts}}}}}
}

func (f *fake) BalanceSheet(_ context.Context, dates []time.Time) (statements.BalanceSheet, error) {
	f.dates = dates
	n := len(dates)
	z := make([]int64, n)
	v := make([]int64, n)
	for i := range v {
		v[i] = 1000
	}
	return statements.BalanceSheet{Dates: dates, Assets: []statements.Section{section(ledger.LiquidAssets, n, 1000)},
		Liabilities: []statements.Section{section(ledger.Equity, n, 1000)}, Result: z, TotalAssets: v, TotalLiabilities: v,
		OpenYears: []statements.OpenYear{{Label: "2025/2026", Start: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC), End: day(6, 30), Amounts: z}}}, f.err
}

func (f *fake) ProfitAndLoss(_ context.Context, ranges []statements.Range) (statements.ProfitAndLoss, error) {
	f.ranges = ranges
	n := len(ranges)
	v := make([]int64, n)
	for i := range v {
		v[i] = 500
	}
	return statements.ProfitAndLoss{Ranges: ranges, Sections: []statements.Section{section(ledger.Revenue, n, 500)},
		GrossMargin: v, Result: v}, f.err
}

func (f *fake) Ageing(_ context.Context, side appstatements.Side, d time.Time) (statements.Ageing, error) {
	f.side = side
	if side != appstatements.Debtors && side != appstatements.Creditors {
		return statements.Ageing{}, appstatements.ErrUnknownSide
	}
	due := day(6, 15)
	return statements.Age(d, []statements.OpenItem{{DocumentID: acc, DocumentType: "invoice", Number: "2026-0001", PartyID: "c1",
		PartyName: "Jan Voorbeeld", Date: day(5, 1), DueDate: &due, Open: 12100}}), f.err
}

func (f *fake) AuditFile(_ context.Context, id, lang string) ([]byte, periods.Year, error) {
	f.lang = lang
	if id != acc {
		return nil, periods.Year{}, periods.ErrYearNotFound
	}
	return []byte(`<?xml version="1.0"?><auditfile/>`), periods.Year{ID: id, Start: day(1, 1), End: day(12, 31)}, f.err
}

func do(t *testing.T, f *fake, path string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	handler.Mount(g, handler.NewHandler(f).WithStock(f).WithFinancial(f).WithAssets(f))
	req := httptest.NewRequest(http.MethodGet, path, nil)
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: middleware.RoleCustomerUser,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		contract(t, path, w)
	}
	return w
}

func contract(t *testing.T, path string, w *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := genstatements.GetSpec()
	require.NoError(t, err)
	spec.Servers = nil
	rt, err := gorillamux.NewRouter(spec)
	require.NoError(t, err)
	probe := httptest.NewRequest(http.MethodGet, path[len("/api/v1"):], nil)
	route, params, err := rt.FindRoute(probe)
	if errors.Is(err, routers.ErrPathNotFound) {
		t.Fatalf("no contract for %s", path)
	}
	require.NoError(t, err)
	in := &openapi3filter.RequestValidationInput{Request: probe, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
	out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: w.Code, Header: w.Header(),
		Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())), Options: &openapi3filter.Options{IncludeResponseStatus: true}}
	require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "response breaks the contract: %d %s", w.Code, w.Body.String())
}

func TestGetBalanceSheet_aColumnPerDate(t *testing.T) {
	f := &fake{}
	w := do(t, f, "/api/v1/balance-sheet?date=2026-06-30&date=2025-12-31")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []time.Time{day(6, 30), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)}, f.dates, "in the order given")
	var resp genstatements.BalanceSheetResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Len(t, resp.Data.Dates, 2)
	assert.True(t, resp.Data.Balanced)
	assert.Equal(t, "Liquide middelen", resp.Data.Assets[0].Groups[0].HeadingName)
	assert.Equal(t, []int64{1000, 1000}, resp.Data.Assets[0].Groups[0].Rows[0].Amounts)
	require.Len(t, resp.Data.OpenYears, 1, "the result per year not closed")
	assert.Equal(t, "2025/2026", resp.Data.OpenYears[0].Year)
	assert.Equal(t, "2025-07-01", resp.Data.OpenYears[0].From.String())
	assert.Len(t, resp.Data.OpenYears[0].Amounts, 2)
}

func TestGetProfitAndLoss_aColumnPerPeriod(t *testing.T) {
	f := &fake{}
	w := do(t, f, "/api/v1/profit-and-loss?from=2026-01-01&to=2026-01-31&from=2026-02-01&to=2026-02-28")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []statements.Range{{From: day(1, 1), To: day(1, 31)}, {From: day(2, 1), To: day(2, 28)}}, f.ranges, "the n-th from with the n-th to")
	var resp genstatements.ProfitAndLossResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, []int64{500, 500}, resp.Data.Result)
	require.Len(t, resp.Data.Ranges, 2)
	assert.Equal(t, genstatements.AccountTypeRevenue, resp.Data.Sections[0].Type)
}

func TestGetProfitAndLoss_unpairedPeriodsAre422(t *testing.T) {
	f := &fake{}
	w := do(t, f, "/api/v1/profit-and-loss?from=2026-01-01&from=2026-02-01&to=2026-01-31")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "REPORT_RANGES_UNPAIRED")
	assert.Nil(t, f.ranges, "the service is not asked")

	w = do(t, f, "/api/v1/profit-and-loss/export?from=2026-02-01&to=2026-01-01")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "REPORT_RANGE_INVALID")
}

func TestGetBalanceSheet_tooManyColumnsIs422(t *testing.T) {
	f := &fake{err: statements.ErrTooManyColumns}
	w := do(t, f, "/api/v1/balance-sheet?date=2026-06-30")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "REPORT_TOO_MANY_COLUMNS")
}

func TestExports_monthColumnsAreNamed(t *testing.T) {
	w := do(t, &fake{}, "/api/v1/profit-and-loss/export?from=2026-01-01&to=2026-01-31&from=2026-04-01&to=2026-06-30&from=2026-01-01&to=2026-12-31&from=2026-01-15&to=2026-02-10&format=csv&lang=en")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "Account,Name,Jan 2026,Q2 2026,2026,15-01-2026 - 10-02-2026")
	assert.Contains(t, w.Header().Get("Content-Disposition"), "profit-and-loss-2026-01-01-2026-01-31.csv")

	w = do(t, &fake{}, "/api/v1/profit-and-loss/export?from=2026-03-01&to=2026-03-31&from=2026-01-01&to=2026-03-31&format=csv&lang=nl")
	assert.Contains(t, w.Body.String(), "mrt 2026,K1 2026")
	w = do(t, &fake{}, "/api/v1/profit-and-loss/export?from=2026-05-01&to=2026-05-31&from=2026-01-01&to=2026-03-31&format=csv&lang=pt-BR")
	assert.Contains(t, w.Body.String(), "mai 2026,1º tri 2026")

	many := "/api/v1/balance-sheet/export?format=pdf"
	for m := 1; m <= 12; m++ {
		many += "&date=" + time.Date(2026, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		many += "&date=" + time.Date(2025, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}
	w = do(t, &fake{}, many)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF")), "24 columns still print")
}

func TestGetProfitAndLoss_badRangeIs422(t *testing.T) {
	f := &fake{err: appstatements.ErrRangeInvalid}
	w := do(t, f, "/api/v1/profit-and-loss?from=2026-02-01&to=2026-01-01")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "REPORT_RANGE_INVALID")
}

func TestGetAgeing(t *testing.T) {
	f := &fake{}
	w := do(t, f, "/api/v1/ageing?side=creditors&date=2026-06-30")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appstatements.Creditors, f.side)
	var resp genstatements.AgeingResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, []int64{0, 12100, 0, 0}, resp.Data.Totals)
	require.Len(t, resp.Data.Parties, 1)
	assert.Equal(t, 60, resp.Data.Parties[0].Items[0].Days)
	assert.NotNil(t, resp.Data.Parties[0].Items[0].DueDate)

	w = do(t, f, "/api/v1/ageing?side=others&date=2026-06-30")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "AGEING_UNKNOWN_SIDE")
}

func TestExports_pdfAndCSVInTheChosenLanguage(t *testing.T) {
	for _, path := range []string{
		"/api/v1/balance-sheet/export?date=2026-06-30",
		"/api/v1/profit-and-loss/export?from=2026-01-01&to=2026-06-30",
		"/api/v1/ageing/export?side=debtors&date=2026-06-30",
	} {
		w := do(t, &fake{}, path)
		require.Equal(t, http.StatusOK, w.Code, path)
		assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"), path)
		assert.True(t, bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF")), path)
		assert.Contains(t, w.Header().Get("Content-Disposition"), ".pdf")
	}

	w := do(t, &fake{}, "/api/v1/balance-sheet/export?date=2026-06-30&format=csv&lang=en")
	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Contains(t, body, "Balance sheet")
	assert.Contains(t, body, "Cash and bank")
	assert.Contains(t, body, "1100,Bank,10.00")
	assert.Contains(t, body, ",2025/2026,0.00", "the result per year not closed")
	assert.Contains(t, w.Header().Get("Content-Disposition"), "balance-sheet-2026-06-30.csv")

	w = do(t, &fake{}, "/api/v1/ageing/export?side=debtors&date=2026-06-30&format=csv")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Ouderdomsanalyse debiteuren", "Dutch by default")
	assert.Contains(t, w.Body.String(), "Jan Voorbeeld,0.00,121.00,0.00,0.00,121.00")

	w = do(t, &fake{}, "/api/v1/profit-and-loss/export?from=2026-01-01&to=2026-06-30&format=csv&lang=pt-BR")
	assert.Contains(t, w.Body.String(), "Demonstração do resultado")
}

func TestExportAuditFile(t *testing.T) {
	f := &fake{}
	w := do(t, f, "/api/v1/financial-years/"+acc+"/auditfile?lang=en")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "application/xml", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "auditfile-2026-01-01-2026-12-31.xaf")
	assert.Equal(t, "en", f.lang)

	w = do(t, f, "/api/v1/financial-years/6f1c3b8e-0000-4000-8000-000000000002/auditfile")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "nl", f.lang)
}
