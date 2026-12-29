package suspense_test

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

	gensuspense "github.com/adirkuhn/commerceos/api/suspense"
	appsuspense "github.com/adirkuhn/commerceos/application/suspense"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/suspense"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/suspense"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

const (
	secret    = "test-secret"
	paymentID = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a21"
	invoiceID = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a22"
	partyID   = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a23"
	txID      = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a24"
	bankID    = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a25"
	accountID = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a26"
	suspID    = "6f1c2a52-6b0c-4a63-9d1f-0c7f6b3d8a27"
)

type fake struct {
	summary suspense.Summary
	list    []appsuspense.WaitingPayment
	filter  suspense.Filter
	booked  string
	err     error
}

func (f *fake) Summary(context.Context) (suspense.Summary, error) { return f.summary, f.err }
func (f *fake) WaitingPayments(_ context.Context, fl suspense.Filter) ([]appsuspense.WaitingPayment, int, error) {
	f.filter = fl
	return f.list, 41, f.err
}
func (f *fake) BookElsewhere(_ context.Context, kind suspense.PaymentKind, id, account string) error {
	f.booked = string(kind) + ":" + id + ">" + account
	return f.err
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

// contract checks the request and response against api/suspense.
func contract(t *testing.T, method, path, body string, w *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := gensuspense.GetSpec()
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

func TestGetSuspenseAccount(t *testing.T) {
	f := &fake{summary: suspense.Summary{AccountID: suspID, BalanceMinor: 650, Bank: suspense.Totals{Count: 3, MoneyInMinor: 150},
		Payments: suspense.Totals{Count: 2, MoneyInMinor: 600}, OtherMinor: 200}}

	w := do(t, f, http.MethodGet, "/api/v1/suspense-account", "", middleware.RoleCustomerUser)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp gensuspense.SuspenseSummaryResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, int64(650), resp.Data.BalanceMinor)
	assert.Equal(t, 3, resp.Data.Bank.Count)
	assert.Equal(t, int64(600), resp.Data.Payments.MoneyInMinor)
	assert.Equal(t, int64(200), resp.Data.OtherMinor)
	assert.False(t, resp.Data.Clear)
	require.NotNil(t, resp.Data.AccountId)
	assert.Equal(t, suspID, resp.Data.AccountId.String())
}

func TestGetSuspenseAccount_without_a_chart_names_no_account(t *testing.T) {
	w := do(t, &fake{}, http.MethodGet, "/api/v1/suspense-account", "", middleware.RoleCustomerOwner)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp gensuspense.SuspenseSummaryResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Nil(t, resp.Data.AccountId)
	assert.True(t, resp.Data.Clear)
}

func TestSuspense_needs_a_token(t *testing.T) {
	w := do(t, &fake{}, http.MethodGet, "/api/v1/suspense-account", "", "")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestListWaitingPayments(t *testing.T) {
	party := partyID
	booked := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	f := &fake{list: []appsuspense.WaitingPayment{{
		Payment: suspense.Payment{Kind: suspense.IncomingPayment, ID: paymentID, DocumentID: invoiceID, DocumentLabel: "B-42", PartyID: &party,
			PartyName: "Beans Ltd", PaidOn: time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC), AmountMinor: 4000, Currency: "EUR"},
		Match: &banking.TransactionSuggestion{FoundTransaction: banking.FoundTransaction{
			Transaction: banking.Transaction{ID: txID, AccountID: bankID, BookingDate: time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC), AmountMinor: -4000,
				CounterpartyName: "BEANS LTD", Description: "B-42"},
			AccountName: "Main", BookedOn: &booked}, Reasons: []banking.Reason{banking.ReasonAmount, banking.ReasonNumber}, Best: true},
	}}}

	w := do(t, f, http.MethodGet, "/api/v1/waiting-payments?direction=out&q=beans&from=2026-11-01&to=2026-11-30&page=2&per_page=20", "",
		middleware.RoleCustomerUser)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	from, to := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, suspense.Filter{Direction: "out", Text: "beans", From: &from, To: &to, Page: 2, PerPage: 20}, f.filter)
	var resp gensuspense.WaitingPaymentListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, 41, resp.Meta.Total)
	require.Len(t, resp.Data, 1)
	p := resp.Data[0]
	assert.Equal(t, gensuspense.Incoming, p.Kind)
	assert.Equal(t, int64(4000), p.AmountMinor)
	assert.Equal(t, int64(-4000), p.MoneyInMinor)
	require.NotNil(t, p.Match)
	assert.Equal(t, txID, p.Match.Id.String())
	assert.Equal(t, int64(-4000), p.Match.OpenMinor)
	assert.Equal(t, []gensuspense.MatchReason{gensuspense.Amount, gensuspense.Number}, p.Match.Reasons)
}

func TestListWaitingPayments_refuses_a_bad_direction(t *testing.T) {
	f := &fake{err: appsuspense.ErrDirection}

	w := do(t, f, http.MethodGet, "/api/v1/waiting-payments", "", middleware.RoleCustomerUser)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestBookWaitingPaymentElsewhere(t *testing.T) {
	f := &fake{}

	w := do(t, f, http.MethodPut, "/api/v1/waiting-payments/invoice/"+paymentID+"/account", `{"ledger_account_id":"`+accountID+`"}`,
		middleware.RoleCustomerAdmin)

	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, "invoice:"+paymentID+">"+accountID, f.booked)
}

func TestBookWaitingPaymentElsewhere_errors(t *testing.T) {
	body := `{"ledger_account_id":"` + accountID + `"}`
	cases := map[string]struct {
		role middleware.Role
		body string
		err  error
		want int
	}{
		"no body":               {middleware.RoleCustomerOwner, `{}`, nil, http.StatusBadRequest},
		"not waiting":           {middleware.RoleCustomerOwner, body, suspense.ErrPaymentNotFound, http.StatusNotFound},
		"the wrong account":     {middleware.RoleCustomerOwner, body, suspense.ErrAccountNotForPayment, http.StatusUnprocessableEntity},
		"a closed period":       {middleware.RoleCustomerOwner, body, periods.ErrLocked, http.StatusConflict},
		"anything else goes on": {middleware.RoleCustomerOwner, body, errors.New("db down"), http.StatusInternalServerError},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fake{err: c.err}
			w := do(t, f, http.MethodPut, "/api/v1/waiting-payments/incoming/"+paymentID+"/account", c.body, c.role)
			assert.Equal(t, c.want, w.Code, w.Body.String())
		})
	}
}
