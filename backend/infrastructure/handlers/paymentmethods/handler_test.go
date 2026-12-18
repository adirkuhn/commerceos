package paymentmethods_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genpm "github.com/adirkuhn/commerceos/api/paymentmethods"
	apppm "github.com/adirkuhn/commerceos/application/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/paymentmethods"
)

func init() { gin.SetMode(gin.TestMode) }

type stub struct {
	gotIn     []apppm.Input
	gotMethod string
	gotUnset  []apppm.Ref
	out       apppm.Overview
	detail    apppm.Detail
	err       error
}

func (s *stub) Method(_ context.Context, channel, code string) (apppm.Detail, error) {
	s.gotMethod = channel + ":" + code
	return s.detail, s.err
}

func (s *stub) Overview(context.Context) (apppm.Overview, error) { return s.out, s.err }
func (s *stub) Save(_ context.Context, in []apppm.Input, unset []apppm.Ref) (apppm.Overview, error) {
	s.gotIn, s.gotUnset = in, unset
	return s.out, s.err
}

func serve(t *testing.T, s *stub, method, body string) *httptest.ResponseRecorder {
	return serveAt(t, s, method, "/payment-methods", body)
}

func serveAt(t *testing.T, s *stub, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	spec, err := genpm.GetSpec()
	require.NoError(t, err)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{SilenceServersWarning: true}))
	genpm.RegisterHandlers(g, handler.NewHandler(s))
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code < 300 {
		spec.Servers = nil
		router, err := gorillamux.NewRouter(spec)
		require.NoError(t, err)
		check := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		check.Header.Set("Content-Type", "application/json")
		route, params, err := router.FindRoute(check)
		require.NoError(t, err)
		in := &openapi3filter.RequestValidationInput{Request: check, PathParams: params, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
		out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: w.Code, Header: w.Header(),
			Options: &openapi3filter.Options{IncludeResponseStatus: true}}
		out.SetBodyBytes(w.Body.Bytes())
		require.NoError(t, openapi3filter.ValidateResponse(context.Background(), out), "the response matches the contract")
	}
	return w
}

func ptr(s string) *string { return &s }

func TestListPaymentMethods(t *testing.T) {
	seen := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	s := &stub{out: apppm.Overview{
		Methods: []apppm.Entry{
			{Method: paymentmethods.Method{Channel: "pos", Code: "Card", Name: "Card terminal", Kind: paymentmethods.KindCardOnline, AccountID: ptr("fa-1")},
				Orders: 12, LastSeen: &seen, Saved: true},
			{Method: paymentmethods.Method{Channel: "woocommerce", Code: "bacs"}, Title: "Bank transfer", Orders: 1, LastSeen: &seen,
				Suggestion: &paymentmethods.Suggestion{NotPaidAtCheckout: true}},
		},
		WithoutMethod: []apppm.WithoutMethod{{Channel: "manual", Orders: 2, LastSeen: &seen}},
		Accounts:      []paymentmethods.Account{{ID: "fa-1", Name: "Revolut", Kind: "payment_provider", Provider: "revolut", Active: true, LedgerCode: ptr("1110")}},
	}}
	w := serve(t, s, http.MethodGet, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{
		"methods":[
			{"channel":"pos","code":"Card","name":"Card terminal","kind":"card_online","account_id":"fa-1","not_paid_at_checkout":false,
			 "title":"","order_count":12,"last_seen_at":"2026-12-07T10:00:00Z","saved":true,"suggestion":null},
			{"channel":"woocommerce","code":"bacs","name":"","kind":"","account_id":null,"not_paid_at_checkout":false,
			 "title":"Bank transfer","order_count":1,"last_seen_at":"2026-12-07T10:00:00Z","saved":false,
			 "suggestion":{"account_id":null,"not_paid_at_checkout":true}}],
		"without_method":[{"channel":"manual","order_count":2,"last_seen_at":"2026-12-07T10:00:00Z"}],
		"accounts":[{"id":"fa-1","name":"Revolut","kind":"payment_provider","provider":"revolut","active":true,"ledger_code":"1110"}]}}`, w.Body.String())
}

func TestUpdatePaymentMethods(t *testing.T) {
	s := &stub{out: apppm.Overview{Methods: []apppm.Entry{}, Accounts: []paymentmethods.Account{}}}
	w := serve(t, s, http.MethodPut, `{"methods":[
		{"channel":"pos","code":"Card","name":"Terminal","kind":"card_online","account_id":"fa-1","not_paid_at_checkout":false},
		{"channel":"woocommerce","code":"cod","name":"","kind":"pay_later","account_id":null,"not_paid_at_checkout":true}],
		"unset":[{"channel":"woocommerce","code":"stripe_cc"}]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []apppm.Input{
		{Channel: "pos", Code: "Card", Name: "Terminal", Kind: "card_online", AccountID: ptr("fa-1")},
		{Channel: "woocommerce", Code: "cod", Kind: "pay_later", NotPaidAtCheckout: true},
	}, s.gotIn)
	assert.Equal(t, []apppm.Ref{{Channel: "woocommerce", Code: "stripe_cc"}}, s.gotUnset)

	w = serve(t, s, http.MethodPut, `{"methods":[],"unset":[{"channel":"pos","code":"Card"}]}`)
	require.Equal(t, http.StatusOK, w.Code, "an undo that only unsets: "+w.Body.String())
	assert.Empty(t, s.gotIn)

	w = serve(t, s, http.MethodPut, `{"methods":[],"unset":[]}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code, "nothing to do")

	w = serve(t, s, http.MethodPut, `{"methods":[{"channel":"pos","code":"Card","name":"","kind":"","account_id":null,"not_paid_at_checkout":false}]}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "unset is sent too, empty when none")

	w = serve(t, s, http.MethodPut, `{"methods":[{"channel":"pos","code":"Card","name":"","kind":""}],"unset":[]}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "a PUT sends every field")

	w = serve(t, s, http.MethodPut, `{"methods":[{"channel":"shop","code":"Card","name":"","kind":"","account_id":null,"not_paid_at_checkout":false}],"unset":[]}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "a channel orders come from")
}

func TestPaymentMethodErrors(t *testing.T) {
	body := `{"methods":[{"channel":"pos","code":"cash","name":"","kind":"","account_id":null,"not_paid_at_checkout":false}],"unset":[]}`
	for _, err := range []error{paymentmethods.ErrInvalid, paymentmethods.ErrNameInvalid, paymentmethods.ErrKindInvalid,
		paymentmethods.ErrAccountAndNotPaid, paymentmethods.ErrAccountNotFound, paymentmethods.ErrTwice} {
		w := serve(t, &stub{err: err}, http.MethodPut, body)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, err.Error())
		code, _, _ := errs.CodeOf(err)
		assert.Contains(t, w.Body.String(), code)
	}
	w := serve(t, &stub{err: errors.New("database gone")}, http.MethodGet, "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "database gone")
}

func TestGetPaymentMethod(t *testing.T) {
	seen := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	s := &stub{detail: apppm.Detail{
		Method: paymentmethods.Method{Channel: "pos", Code: "Card", Name: "Card terminal"}, Saved: true,
		Recent: []paymentmethods.RecentOrder{{ID: "o-1", Number: "POS-7", OccurredAt: seen, TotalMinor: 1250, Currency: "EUR"}},
	}}
	w := serveAt(t, s, http.MethodGet, "/payment-method?channel=pos&code=Card%20x", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "pos:Card x", s.gotMethod)
	assert.JSONEq(t, `{"data":{"channel":"pos","code":"Card","name":"Card terminal","kind":"","account_id":null,"not_paid_at_checkout":false,"saved":true,
		"recent_orders":[{"id":"o-1","number":"POS-7","occurred_at":"2026-12-07T10:00:00Z","total_minor":1250,"currency":"EUR"}]}}`, w.Body.String())

	w = serveAt(t, &stub{err: paymentmethods.ErrNotFound}, http.MethodGet, "/payment-method?channel=pos&code=x", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = serveAt(t, s, http.MethodGet, "/payment-method?channel=pos", "")
	assert.Equal(t, http.StatusBadRequest, w.Code, "a code")
}
