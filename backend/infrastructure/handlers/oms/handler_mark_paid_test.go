package oms_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type stubMarkPaid struct {
	err        error
	gotOrderID string
	gotUserID  string
}

func (s *stubMarkPaid) MarkPaid(_ context.Context, salesOrderID, userID string) (*omsDomain.SalesOrder, error) {
	s.gotOrderID, s.gotUserID = salesOrderID, userID
	if s.err != nil {
		return nil, s.err
	}
	return &omsDomain.SalesOrder{ID: salesOrderID, Status: omsDomain.SalesOrderStatusProcessing}, nil
}

func TestMarkSalesOrderPaid_returnsThePaidOrder(t *testing.T) {
	uc := &stubMarkPaid{}
	r := newTestRouterAs(middleware.RoleCustomerUser, newLockStubs(), uc)

	w := doRequest(r, "POST", "/api/v1/sales-orders/so-1/mark-paid", nil)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "so-1", uc.gotOrderID)
	assert.Equal(t, "00000000-0000-4000-8000-000000000001", uc.gotUserID)
	assert.Contains(t, w.Body.String(), `"status":"processing"`)
}

func TestMarkSalesOrderPaid_alreadyPaidOrCancelledIsUnprocessable(t *testing.T) {
	for _, err := range []error{omsDomain.ErrSalesOrderAlreadyPaid, omsDomain.ErrSalesOrderNotPayable} {
		r := newTestRouterAs(middleware.RoleCustomerUser, newLockStubs(), &stubMarkPaid{err: err})
		w := doRequest(r, "POST", "/api/v1/sales-orders/so-1/mark-paid", nil)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, err)
	}
}
