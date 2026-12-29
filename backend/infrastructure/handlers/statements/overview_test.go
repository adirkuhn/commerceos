package statements_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genstatements "github.com/adirkuhn/commerceos/api/statements"
	"github.com/adirkuhn/commerceos/application/finoverview"
	appvat "github.com/adirkuhn/commerceos/application/vatreturn"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/statements"
	"github.com/adirkuhn/commerceos/domain/vatreturn"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/statements"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type fakeOverview struct {
	o   finoverview.Overview
	err error
}

func (f fakeOverview) Get(context.Context) (finoverview.Overview, error) { return f.o, f.err }

func getOverview(t *testing.T, f fakeOverview) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(secret)))
	handler.Mount(g, handler.NewHandler(&fake{}).WithOverview(f))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/financial-overview", nil)
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: middleware.RoleCustomerOwner,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	contract(t, "/api/v1/financial-overview", w)
	return w
}

func TestGetFinancialOverview_full(t *testing.T) {
	led, fin := acc, "6f1c3b8e-0000-4000-8000-000000000002"
	at := day(12, 3)
	o := finoverview.Overview{Today: day(12, 5), Currency: "EUR", Ledger: true,
		Cash: &finoverview.Cash{TotalMinor: 130000, Accounts: []finoverview.CashAccount{
			{LedgerAccountID: led, FinancialAccountID: fin, Name: "Main account", Kind: banking.KindBank, BalanceMinor: 125000, LastImportAt: &at},
			{LedgerAccountID: led, Name: "Cash", BalanceMinor: 5000},
		}},
		Receivables: &finoverview.Open{TotalMinor: 30000, OverdueMinor: 10000, Documents: 3, Overdue: 1},
		Payables:    &finoverview.Open{},
		VAT: &appvat.DueReturn{Summary: appvat.Summary{Period: vatreturn.Period{ID: acc, Start: day(10, 1), End: day(12, 31)}, Status: appvat.Open,
			Boxes: vatreturn.Whole{vatreturn.Box1a: {VAT: 210}}}, Deadline: time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)},
		OSS: &appvat.DueOSSQuarter{Start: day(10, 1), End: day(12, 31), VATMinor: 1900, Deadline: time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)},
		Profit: &finoverview.Profit{Range: statements.Range{From: day(1, 1), To: day(12, 5)},
			Compare: statements.Range{From: day(1, 1).AddDate(-1, 0, 0), To: day(12, 5).AddDate(-1, 0, 0)}, RevenueMinor: 90000, ResultMinor: 40000},
		Attention:   &finoverview.Attention{PostingProblems: 2, OpenTransactions: 7, DraftDocuments: 3, RulePaymentFailed: 1, MissingRoles: []finoverview.MissingRole{finoverview.MissingStock}},
		Unavailable: []finoverview.Section{finoverview.SectionOSS},
	}
	w := getOverview(t, fakeOverview{o: o})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genstatements.FinancialOverviewResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	d := resp.Data
	assert.Equal(t, "2026-12-05", d.Today.String())
	require.NotNil(t, d.Cash)
	assert.Len(t, d.Cash.Accounts, 2)
	assert.NotNil(t, d.Cash.Accounts[0].FinancialAccountId)
	assert.Nil(t, d.Cash.Accounts[1].FinancialAccountId)
	require.NotNil(t, d.Vat)
	assert.Equal(t, int64(21000), d.Vat.PayableMinor, "whole euros as minor units")
	assert.Equal(t, "2027-01-31", d.Vat.Deadline.String())
	assert.Equal(t, int64(1900), d.Oss.VatMinor)
	assert.Equal(t, int64(40000), d.Profit.ResultMinor)
	assert.Equal(t, []genstatements.OverviewAttentionMissingRoles{genstatements.OverviewAttentionMissingRolesStock}, d.Attention.MissingRoles)
	assert.Equal(t, 1, d.Attention.RulePaymentFailed)
	assert.Equal(t, []genstatements.FinancialOverviewUnavailable{genstatements.FinancialOverviewUnavailableOss}, d.Unavailable)
}

func TestGetFinancialOverview_withoutChart(t *testing.T) {
	w := getOverview(t, fakeOverview{o: finoverview.Overview{Today: day(12, 5), Attention: &finoverview.Attention{MissingRoles: []finoverview.MissingRole{}}}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genstatements.FinancialOverviewResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.False(t, resp.Data.Ledger)
	assert.Nil(t, resp.Data.Cash)
	assert.NotNil(t, resp.Data.Unavailable)
}

func TestGetFinancialOverview_staffIs403(t *testing.T) {
	w := getOverview(t, fakeOverview{err: finoverview.ErrAdminOnly})
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "FINANCIAL_OVERVIEW_ADMIN_ONLY")
}
