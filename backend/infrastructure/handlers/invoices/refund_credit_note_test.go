package invoices_test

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

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// "Make credit note" on a refund recorded after its invoice was issued
// (#295, PR 3).

type refundCreditStub struct {
	stubService
	gotRefund string
	note      invoices.Invoice
	failWith  error
}

func (s *refundCreditStub) MakeRefundCreditNote(_ context.Context, refundID string) (*invoices.Invoice, error) {
	s.gotRefund = refundID
	if s.failWith != nil {
		return nil, s.failWith
	}
	return &s.note, nil
}

const refundSecret = "refund-credit-secret"

type rulePerms map[iamDomain.Rule]bool

func (p rulePerms) HasPermission(_ context.Context, _ string, rule iamDomain.Rule) (bool, error) {
	return p[rule], nil
}

// guarded mounts the invoice routes behind the JWT and the role guard, as
// the API does, with the route's rule.
func guarded(s invoicehandler.Service, perms rulePerms) *gin.Engine {
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(middleware.JWT([]byte(refundSecret)))
	guard := middleware.NewRoleGuard(middleware.RouteAccess{
		Systems: map[string]middleware.System{"sales-order-refunds": {Name: "oms"}, "invoices": {Name: "oms"}},
		Named:   map[string]iamDomain.Rule{"POST /api/v1/sales-order-refunds/:refundId/credit-note": "oms.line_item.refund"},
	}, perms)
	g.Use(guard.Handler())
	geninvoices.RegisterHandlers(g, invoicehandler.NewHandler(s, docs))
	guard.Load(r.Routes())
	return r
}

func bearer(t *testing.T, role middleware.Role) string {
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{UserID: "00000000-0000-4000-8000-000000000001", TenantID: "00000000-0000-4000-8000-0000000000a1", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(refundSecret))
	require.NoError(t, err)
	return s
}

func postCreditNote(r *gin.Engine, tok string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sales-order-refunds/r-1/credit-note", nil)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func refundNote() invoices.Invoice {
	invID, paidOn, payment := "inv-1", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), "pay-2"
	return invoices.Invoice{ID: "cn-1", Status: invoices.Draft, Currency: "EUR", Language: "en", CreditsInvoiceID: &invID, CreditsNumber: "2026-0001",
		CreditedRefunds: []invoices.CreditedRefund{{ID: "r-1", SalesOrderID: "order-1", OrderNumber: "CO-1042", ItemName: "Product B", Quantity: 1,
			AmountMinor: 545, Currency: "EUR", PaidOn: &paidOn, InvoicePaymentID: &payment}}}
}

func TestMakeRefundCreditNote_returnsTheDraftWithItsRefunds(t *testing.T) {
	s := &refundCreditStub{note: refundNote()}

	w := postCreditNote(guarded(s, nil), bearer(t, middleware.RoleCustomerAdmin))

	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "r-1", s.gotRefund)
	var body geninvoices.InvoiceResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "cn-1", body.Data.Id)
	require.NotNil(t, body.Data.CreditedRefunds)
	require.Len(t, *body.Data.CreditedRefunds, 1)
	r := (*body.Data.CreditedRefunds)[0]
	assert.Equal(t, "r-1", r.Id)
	assert.Equal(t, "CO-1042", r.OrderNumber)
	assert.Equal(t, int64(545), r.AmountMinor)
	require.NotNil(t, r.PaidOn)
	assert.Equal(t, "2026-12-20", r.PaidOn.String())
	assert.Equal(t, "pay-2", *r.InvoicePaymentId)
}

func TestMakeRefundCreditNote_needsSignInAndTheRefundRule(t *testing.T) {
	s := &refundCreditStub{note: refundNote()}
	assert.Equal(t, http.StatusUnauthorized, postCreditNote(guarded(s, nil), "").Code)

	w := postCreditNote(guarded(s, rulePerms{}), bearer(t, middleware.RoleCustomerUser))
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "READ_ONLY_ROLE")
	assert.Empty(t, s.gotRefund)

	w = postCreditNote(guarded(s, rulePerms{"oms.line_item.refund": true}), bearer(t, middleware.RoleCustomerUser))
	assert.Equal(t, http.StatusCreated, w.Code, w.Body.String())
}

func TestMakeRefundCreditNote_errors(t *testing.T) {
	cases := map[error]int{
		oms.ErrSalesOrderRefundNotFound:  http.StatusNotFound,
		oms.ErrRefundCredited:            http.StatusConflict,
		oms.ErrRefundInInvoice:           http.StatusConflict,
		oms.ErrRefundNoIssuedInvoice:     http.StatusConflict,
		invoices.ErrNothingToCredit:      http.StatusConflict,
		oms.ErrRefundNothingToCredit:     http.StatusUnprocessableEntity,
		oms.ErrRefundLineGone:            http.StatusUnprocessableEntity,
		invoices.ErrCreditExceedsInvoice: http.StatusUnprocessableEntity,
	}
	for err, status := range cases {
		s := &refundCreditStub{failWith: err}
		w := postCreditNote(guarded(s, nil), bearer(t, middleware.RoleCustomerOwner))
		assert.Equal(t, status, w.Code, err.Error())
	}
}

// A service without refund credit notes answers 500, not a credit note.
func TestMakeRefundCreditNote_notWired(t *testing.T) {
	w := postCreditNote(guarded(&stubService{}, nil), bearer(t, middleware.RoleCustomerOwner))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
