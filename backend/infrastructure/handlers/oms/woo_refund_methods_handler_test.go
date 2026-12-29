package oms_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	omshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubWooRefundMethods struct {
	got []appoms.WooRefundMethodInput
	err error
}

func (s *stubWooRefundMethods) List(context.Context) ([]omsDomain.WooRefundMethodEntry, error) {
	if s.err != nil {
		return nil, s.err
	}
	age := 30
	return []omsDomain.WooRefundMethodEntry{
		{WooRefundMethod: omsDomain.WooRefundMethod{PaymentMethod: "bacs", Mode: omsDomain.WooRefundByHand}, Title: "Bank transfer", Orders: 2},
		{WooRefundMethod: omsDomain.WooRefundMethod{PaymentMethod: "stripe", Mode: omsDomain.WooRefundThroughGateway, MaxOrderAgeDays: &age, RecheckAfterHours: 48}, Title: "Card", Orders: 9, Saved: true},
	}, nil
}

func (s *stubWooRefundMethods) Update(ctx context.Context, in []appoms.WooRefundMethodInput) ([]omsDomain.WooRefundMethodEntry, error) {
	s.got = in
	return s.List(ctx)
}

const wooMethodsSecret = "woo-refund-methods-secret"

type wooMethodPerms map[iamDomain.Rule]bool

func (p wooMethodPerms) HasPermission(_ context.Context, _ string, rule iamDomain.Rule) (bool, error) {
	return p[rule], nil
}

// wooMethodsRouter mounts the oms routes behind the JWT and the role guard,
// as the API does.
func wooMethodsRouter(uc *stubWooRefundMethods, perms wooMethodPerms) *gin.Engine {
	h := refundsHandler(&stubListSalesOrders{}, &stubGetSalesOrder{}, &stubRefunds{})
	if uc != nil {
		h = h.WithWooRefundMethods(uc)
	}
	return guardedOMS(h, perms)
}

func guardedOMS(h *omshandler.Handler, perms wooMethodPerms) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(wooMethodsSecret)))
	guard := middleware.NewRoleGuard(middleware.RouteAccess{Systems: map[string]middleware.System{"woocommerce-refund-methods": {Name: "oms"}}}, perms)
	g.Use(guard.Handler())
	genoms.RegisterHandlers(g, h)
	guard.Load(r.Routes())
	return r
}

func wooMethodsRequest(t *testing.T, r *gin.Engine, method string, role middleware.Role, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, "/api/v1/woocommerce-refund-methods", &buf)
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: role,
			RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(wooMethodsSecret))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestListWooCommerceRefundMethods(t *testing.T) {
	w := wooMethodsRequest(t, wooMethodsRouter(&stubWooRefundMethods{}, nil), http.MethodGet, middleware.RoleCustomerUser, nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genoms.WooCommerceRefundMethodsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	age := 30
	assert.Equal(t, []genoms.WooCommerceRefundMethod{
		{PaymentMethod: "bacs", Title: "Bank transfer", Orders: 2, Mode: genoms.WooCommerceRefundModeByHand},
		{PaymentMethod: "stripe", Title: "Card", Orders: 9, Mode: genoms.WooCommerceRefundModeGateway, MaxOrderAgeDays: &age, RecheckAfterHours: 48, Saved: true},
	}, *resp.Data)
	assert.Contains(t, w.Body.String(), `"max_order_age_days":null`, "no limit is null, not left out")
}

func TestListWooCommerceRefundMethods_errors(t *testing.T) {
	w := wooMethodsRequest(t, wooMethodsRouter(&stubWooRefundMethods{}, nil), http.MethodGet, "", nil)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	w = wooMethodsRequest(t, wooMethodsRouter(&stubWooRefundMethods{err: errors.New("db down")}, nil), http.MethodGet, middleware.RoleCustomerAdmin, nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	w = wooMethodsRequest(t, wooMethodsRouter(nil, nil), http.MethodGet, middleware.RoleCustomerAdmin, nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code, "not wired")
}

func TestUpdateWooCommerceRefundMethods_sendsOnlyTheMethodsGiven(t *testing.T) {
	uc := &stubWooRefundMethods{}
	w := wooMethodsRequest(t, wooMethodsRouter(uc, nil), http.MethodPut, middleware.RoleCustomerAdmin,
		map[string]any{"methods": []map[string]any{{"payment_method": "stripe", "mode": "gateway", "max_order_age_days": 30, "recheck_after_hours": 48},
			{"payment_method": "bacs", "mode": "record", "max_order_age_days": nil, "recheck_after_hours": 0}}})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	age := 30
	assert.Equal(t, []appoms.WooRefundMethodInput{
		{PaymentMethod: "stripe", Mode: "gateway", MaxOrderAgeDays: &age, RecheckAfterHours: 48},
		{PaymentMethod: "bacs", Mode: "record"},
	}, uc.got)
	assert.Contains(t, w.Body.String(), `"payment_method":"stripe"`)
}

func TestUpdateWooCommerceRefundMethods_access(t *testing.T) {
	body := map[string]any{"methods": []map[string]any{{"payment_method": "stripe", "mode": "gateway", "recheck_after_hours": 0}}}

	w := wooMethodsRequest(t, wooMethodsRouter(&stubWooRefundMethods{}, nil), http.MethodPut, "", body)
	assert.Equal(t, http.StatusUnauthorized, w.Code)

	uc := &stubWooRefundMethods{}
	w = wooMethodsRequest(t, wooMethodsRouter(uc, nil), http.MethodPut, middleware.RoleCustomerUser, body)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "oms.woocommerce_refund_methods.update")
	assert.Nil(t, uc.got)

	w = wooMethodsRequest(t, wooMethodsRouter(uc, wooMethodPerms{"oms.woocommerce_refund_methods.update": true}), http.MethodPut, middleware.RoleCustomerUser, body)
	assert.Equal(t, http.StatusOK, w.Code, "a user whose group holds the rule")
}

func TestUpdateWooCommerceRefundMethods_errors(t *testing.T) {
	w := wooMethodsRequest(t, wooMethodsRouter(&stubWooRefundMethods{}, nil), http.MethodPut, middleware.RoleCustomerAdmin, "nope")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	many := make([]map[string]any, 51)
	for i := range many {
		many[i] = map[string]any{"payment_method": "x", "mode": "gateway", "recheck_after_hours": 0}
	}
	uc := &stubWooRefundMethods{}
	w = wooMethodsRequest(t, wooMethodsRouter(uc, nil), http.MethodPut, middleware.RoleCustomerAdmin, map[string]any{"methods": many})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Nil(t, uc.got)

	body := map[string]any{"methods": []map[string]any{{"payment_method": "x", "mode": "maybe", "recheck_after_hours": 0}}}
	for err, code := range map[error]int{
		omsDomain.ErrWooRefundModeUnknown:      http.StatusUnprocessableEntity,
		omsDomain.ErrWooRefundMaxAgeInvalid:    http.StatusUnprocessableEntity,
		omsDomain.ErrWooRefundRecheckInvalid:   http.StatusUnprocessableEntity,
		omsDomain.ErrWooRefundMethodInvalid:    http.StatusUnprocessableEntity,
		omsDomain.ErrWooRefundMethodsEmpty:     http.StatusUnprocessableEntity,
		omsDomain.ErrWooRefundMethodGivenTwice: http.StatusUnprocessableEntity,
		errors.New("db down"):                  http.StatusInternalServerError,
	} {
		w := wooMethodsRequest(t, wooMethodsRouter(&stubWooRefundMethods{err: err}, nil), http.MethodPut, middleware.RoleCustomerAdmin, body)
		assert.Equal(t, code, w.Code, err.Error())
	}
	w = wooMethodsRequest(t, wooMethodsRouter(&stubWooRefundMethods{err: omsDomain.ErrWooRefundModeUnknown}, nil), http.MethodPut, middleware.RoleCustomerAdmin, body)
	assert.Contains(t, w.Body.String(), "WOOCOMMERCE_REFUND_MODE_UNKNOWN")

	w = wooMethodsRequest(t, wooMethodsRouter(nil, nil), http.MethodPut, middleware.RoleCustomerAdmin, body)
	assert.Equal(t, http.StatusInternalServerError, w.Code, "not wired")
}
