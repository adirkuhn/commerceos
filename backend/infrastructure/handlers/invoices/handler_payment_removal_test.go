package invoices_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	geninvoices "github.com/adirkuhn/commerceos/api/invoices"
	"github.com/adirkuhn/commerceos/domain/oms"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubRemoval struct {
	err                           error
	gotInvoice, gotPayment, gotBy string
}

func (s *stubRemoval) RemoveFromInvoice(_ context.Context, invoiceID, paymentID, userID string) error {
	s.gotInvoice, s.gotPayment, s.gotBy = invoiceID, paymentID, userID
	return s.err
}

func serveRemoval(s *stubService, removal *stubRemoval) *httptest.ResponseRecorder {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("jwt_claims", &middleware.Claims{UserID: "user-1", TenantID: "00000000-0000-4000-8000-0000000000a1"})
	})
	geninvoices.RegisterHandlers(r.Group("/api/v1"), invoicehandler.NewHandler(s, docs).WithPaymentRemoval(removal))
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/invoices/inv-1/payments/pay-1", &bytes.Buffer{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// #282: a payment is deleted through the removal of an order's payment,
// so one recorded from the order takes the order's payment along.
func TestDeleteInvoicePayment_goesThroughThePaymentRemoval(t *testing.T) {
	s := &stubService{inv: issued()}
	removal := &stubRemoval{}

	w := serveRemoval(s, removal)

	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"inv-1", "pay-1", "user-1"}, []string{removal.gotInvoice, removal.gotPayment, removal.gotBy})
	assert.NotContains(t, s.calls, "deletePayment", "the removal deletes it")
}

func TestDeleteInvoicePayment_anOrdersRefusalIsAConflict(t *testing.T) {
	w := serveRemoval(&stubService{inv: issued()}, &stubRemoval{err: oms.ErrPaymentRemovalChannel})
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "SALES_ORDER_PAYMENT_CHANNEL_OWNED")
}
