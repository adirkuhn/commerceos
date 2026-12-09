package oms_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubUsedShippingMethods struct {
	out []omsDomain.UsedShippingMethod
	err error
}

func (s stubUsedShippingMethods) Execute(context.Context) ([]omsDomain.UsedShippingMethod, error) {
	return s.out, s.err
}

func TestListUsedShippingMethods_ListsThem(t *testing.T) {
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	h := newTestHandler().WithUsedShippingMethods(stubUsedShippingMethods{
		out: []omsDomain.UsedShippingMethod{{Method: "cb_frozen_delivery", Title: "Entrega de congelados", Orders: 2, LastUsedAt: at}},
	})

	w := doRequest(routerFor(middleware.RoleCustomerUser, h), "GET", "/api/v1/sales-orders/shipping-methods", nil)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[{"method":"cb_frozen_delivery","title":"Entrega de congelados","orders":2,"last_used_at":"2026-12-03T10:00:00Z"}]}`, w.Body.String())
}

func TestListUsedShippingMethods_EmptyIsAnEmptyList(t *testing.T) {
	h := newTestHandler().WithUsedShippingMethods(stubUsedShippingMethods{})

	w := doRequest(routerFor(middleware.RoleCustomerUser, h), "GET", "/api/v1/sales-orders/shipping-methods", nil)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[]}`, w.Body.String())
}

func TestListUsedShippingMethods_ReadErrorIsInternal(t *testing.T) {
	h := newTestHandler().WithUsedShippingMethods(stubUsedShippingMethods{err: errors.New("db down")})

	w := doRequest(routerFor(middleware.RoleCustomerUser, h), "GET", "/api/v1/sales-orders/shipping-methods", nil)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
