package oms_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	invoicesDomain "github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubPaymentRemoval struct {
	err        error
	check      appoms.PaymentRemovalCheck
	gotOrderID string
	gotUserID  string
}

func (s *stubPaymentRemoval) Check(_ context.Context, salesOrderID string) (*appoms.PaymentRemovalCheck, error) {
	s.gotOrderID = salesOrderID
	if s.err != nil {
		return nil, s.err
	}
	return &s.check, nil
}

func (s *stubPaymentRemoval) RemoveFromOrder(_ context.Context, salesOrderID, userID string) (*omsDomain.SalesOrder, error) {
	s.gotOrderID, s.gotUserID = salesOrderID, userID
	if s.err != nil {
		return nil, s.err
	}
	return &omsDomain.SalesOrder{ID: salesOrderID, Status: omsDomain.SalesOrderStatusAwaitingPayment}, nil
}

func removalRouter(uc *stubPaymentRemoval) *gin.Engine {
	return routerFor(middleware.RoleCustomerAdmin, newTestHandler().WithPaymentRemoval(uc))
}

func TestRemoveSalesOrderPayment_returnsTheUnpaidOrder(t *testing.T) {
	uc := &stubPaymentRemoval{}
	w := doRequest(removalRouter(uc), "DELETE", "/api/v1/sales-orders/so-1/payment", nil)

	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "so-1", uc.gotOrderID)
	assert.Equal(t, "00000000-0000-4000-8000-000000000001", uc.gotUserID)
	assert.Contains(t, w.Body.String(), `"status":"awaiting_payment"`)
}

func TestRemoveSalesOrderPayment_refusalsAreConflictsWithTheirCode(t *testing.T) {
	for _, err := range []error{omsDomain.ErrPaymentRemovalRefunded, omsDomain.ErrPaymentRemovalChannel, omsDomain.ErrPaymentRemovalBanked,
		omsDomain.ErrPaymentRemovalLocked, omsDomain.ErrPaymentRemovalNotPaid, omsDomain.ErrPaymentRemovalPaidByInvoice, omsDomain.ErrPaymentRemovalCancelled} {
		w := doRequest(removalRouter(&stubPaymentRemoval{err: err}), "DELETE", "/api/v1/sales-orders/so-1/payment", nil)
		assert.Equal(t, http.StatusConflict, w.Code, err)
		var body struct{ Error struct{ Code string } }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		assert.Contains(t, body.Error.Code, "SALES_ORDER_PAYMENT_")
	}
	w := doRequest(removalRouter(&stubPaymentRemoval{err: omsDomain.ErrSalesOrderNotFound}), "DELETE", "/api/v1/sales-orders/so-1/payment", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestGetSalesOrderPaymentRemoval_saysWhyAndWhatGoesWithIt(t *testing.T) {
	uc := &stubPaymentRemoval{check: appoms.PaymentRemovalCheck{Refusal: omsDomain.ErrPaymentRemovalChannel,
		Invoice: &invoicesDomain.Invoice{ID: "inv-1", Number: "2026-0007"}, InvoicePaymentIDs: []string{"pay-1"}}}
	w := doRequest(removalRouter(uc), "GET", "/api/v1/sales-orders/so-1/payment-removal", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body genoms.PaymentRemovalResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.NotNil(t, body.Data)
	assert.False(t, body.Data.Allowed)
	assert.Equal(t, "SALES_ORDER_PAYMENT_CHANNEL_OWNED", body.Data.Code)
	assert.NotEmpty(t, body.Data.Message)
	assert.Equal(t, "inv-1", *body.Data.InvoiceId)
	assert.Equal(t, "2026-0007", *body.Data.InvoiceNumber)
	assert.Equal(t, []string{"pay-1"}, body.Data.InvoicePaymentIds)

	w = doRequest(removalRouter(&stubPaymentRemoval{}), "GET", "/api/v1/sales-orders/so-1/payment-removal", nil)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.True(t, body.Data.Allowed)
	assert.Empty(t, body.Data.Code)
	assert.Nil(t, body.Data.InvoiceId)
	assert.Equal(t, []string{}, body.Data.InvoicePaymentIds)
}
