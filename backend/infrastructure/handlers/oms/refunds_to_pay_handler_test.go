package oms_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubRefundsToPay struct {
	got omsDomain.RefundsToPayFilter
	err error
}

func (s *stubRefundsToPay) Execute(_ context.Context, f omsDomain.RefundsToPayFilter) (omsDomain.RefundsToPayPage, error) {
	s.got = f
	if s.err != nil {
		return omsDomain.RefundsToPayPage{}, s.err
	}
	customer, channel := "cust-1", "chan-1"
	return omsDomain.RefundsToPayPage{
		Total:   1,
		ByState: map[omsDomain.DispatchState]int64{omsDomain.DispatchFailed: 1, omsDomain.DispatchByHand: 4},
		Refunds: []omsDomain.RefundToPay{{
			Refund: omsDomain.SalesOrderRefund{ID: "r-1", SalesOrderID: "so-1", ItemName: "Product B", Quantity: 1, AmountMinorUnits: 545,
				CurrencyCode: "EUR", State: omsDomain.RefundStateOpen, Route: "woocommerce", DispatchState: omsDomain.DispatchFailed,
				LastError: "gateway can't refund"},
			OrderNumber: "1001", OrderedAt: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC), CustomerID: &customer, CustomerName: "Ada Example",
			PaymentMethod: "iDEAL", SalesChannelID: &channel, SalesChannel: "Example shop", Origin: "woocommerce",
			ShopOrderURL: "https://shop.example/wp-admin/admin.php?page=wc-orders&action=edit&id=1234",
		}},
	}, nil
}

type stubRefundSettings struct {
	got map[string]bool
	err error
}

func (s *stubRefundSettings) Get(context.Context) ([]omsDomain.AutoRefundRouteSetting, error) {
	if s.err != nil {
		return nil, s.err
	}
	return omsDomain.AutoRefundSettings{}.List(), nil
}

func (s *stubRefundSettings) Update(_ context.Context, changes map[string]bool) ([]omsDomain.AutoRefundRouteSetting, error) {
	s.got = changes
	if s.err != nil {
		return nil, s.err
	}
	return omsDomain.AutoRefundSettings(changes).List(), nil
}

func refundsToPayRouter(list *stubRefundsToPay, settings *stubRefundSettings) *gin.Engine {
	h := refundsHandler(&stubListSalesOrders{}, &stubGetSalesOrder{}, &stubRefunds{})
	if list != nil {
		h = h.WithRefundsToPay(list)
	}
	if settings != nil {
		h = h.WithRefundSettings(settings)
	}
	return routerFor(middleware.RoleCustomerUser, h)
}

func TestListRefundsToPay_returnsTheRefundsWithTheirOrder(t *testing.T) {
	uc := &stubRefundsToPay{}
	w := doRequest(refundsToPayRouter(uc, nil), "GET",
		"/api/v1/sales-order-refunds?state=failed&state=check_by_hand&route=woocommerce&sales_channel_id=6f1c2a1e-3d4b-4c5d-8e9f-0a1b2c3d4e5f&page=2&per_page=10", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []omsDomain.DispatchState{omsDomain.DispatchFailed, omsDomain.DispatchCheckByHand}, uc.got.States)
	require.NotNil(t, uc.got.Route)
	assert.Equal(t, "woocommerce", *uc.got.Route)
	require.NotNil(t, uc.got.SalesChannelID)
	assert.Equal(t, "6f1c2a1e-3d4b-4c5d-8e9f-0a1b2c3d4e5f", *uc.got.SalesChannelID)
	assert.Equal(t, 2, uc.got.Page)
	assert.Equal(t, 10, uc.got.PerPage)

	var resp genoms.RefundToPayListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	assert.Equal(t, int64(1), resp.Data.Total)
	assert.Equal(t, genoms.RefundToPayCounts{Failed: 1, ByHand: 4}, resp.Data.ByState)
	require.Len(t, resp.Data.Refunds, 1)
	r := resp.Data.Refunds[0]
	assert.Equal(t, "1001", r.OrderNumber)
	assert.Equal(t, "so-1", r.Refund.SalesOrderId)
	assert.Equal(t, "Ada Example", r.CustomerName)
	assert.Equal(t, "cust-1", *r.CustomerId)
	assert.Equal(t, "iDEAL", r.PaymentMethod)
	assert.Equal(t, "Example shop", r.SalesChannelName)
	assert.Equal(t, "https://shop.example/wp-admin/admin.php?page=wc-orders&action=edit&id=1234", r.ShopOrderUrl)
	assert.Equal(t, genoms.SalesOrderRefundDispatchState("failed"), r.Refund.DispatchState)
	assert.Equal(t, "gateway can't refund", r.Refund.LastError)
}

func TestListRefundsToPay_noFiltersAndErrors(t *testing.T) {
	uc := &stubRefundsToPay{}
	w := doRequest(refundsToPayRouter(uc, nil), "GET", "/api/v1/sales-order-refunds", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, uc.got.States)
	assert.Nil(t, uc.got.Route)

	w = doRequest(refundsToPayRouter(&stubRefundsToPay{}, nil), "GET", "/api/v1/sales-order-refunds?state=paid_by_hand", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), "REFUNDS_TO_PAY_STATE_INVALID")

	w = doRequest(refundsToPayRouter(&stubRefundsToPay{}, nil), "GET", "/api/v1/sales-order-refunds?sales_channel_id=nope", nil)
	assert.Equal(t, http.StatusBadRequest, w.Code, "not a uuid")

	w = doRequest(refundsToPayRouter(&stubRefundsToPay{err: errors.New("db down")}, nil), "GET", "/api/v1/sales-order-refunds", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)

	w = doRequest(refundsToPayRouter(nil, nil), "GET", "/api/v1/sales-order-refunds", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code, "not wired")
}

func TestGetRefundSettings_listsEveryRoute(t *testing.T) {
	w := doRequest(refundsToPayRouter(nil, &stubRefundSettings{}), "GET", "/api/v1/sales-order-refund-settings", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp genoms.RefundSettingsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	assert.Equal(t, []genoms.RefundRouteSetting{
		{Route: "woocommerce", Automatic: false, DefaultAutomatic: false},
		{Route: "stripe", Automatic: true, DefaultAutomatic: true},
		{Route: "revolut", Automatic: true, DefaultAutomatic: true},
	}, resp.Data.Routes)

	w = doRequest(refundsToPayRouter(nil, &stubRefundSettings{err: errors.New("db down")}), "GET", "/api/v1/sales-order-refund-settings", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	w = doRequest(refundsToPayRouter(nil, nil), "GET", "/api/v1/sales-order-refund-settings", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code, "not wired")
}

func TestUpdateRefundSettings_switchesTheGivenRoutes(t *testing.T) {
	uc := &stubRefundSettings{}
	w := doRequest(refundsToPayRouter(nil, uc), "PUT", "/api/v1/sales-order-refund-settings",
		map[string]any{"routes": []map[string]any{{"route": "woocommerce", "automatic": true}}})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, map[string]bool{"woocommerce": true}, uc.got)
	assert.Contains(t, w.Body.String(), `{"automatic":true,"default_automatic":false,"route":"woocommerce"}`)
}

func TestUpdateRefundSettings_errors(t *testing.T) {
	w := doRequest(refundsToPayRouter(nil, &stubRefundSettings{}), "PUT", "/api/v1/sales-order-refund-settings", "nope")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	many := make([]map[string]any, 11)
	for i := range many {
		many[i] = map[string]any{"route": "stripe", "automatic": true}
	}
	uc := &stubRefundSettings{}
	w = doRequest(refundsToPayRouter(nil, uc), "PUT", "/api/v1/sales-order-refund-settings", map[string]any{"routes": many})
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Nil(t, uc.got)

	for err, code := range map[error]int{
		omsDomain.ErrRefundRouteUnknown:  http.StatusUnprocessableEntity,
		omsDomain.ErrRefundSettingsEmpty: http.StatusUnprocessableEntity,
		errors.New("db down"):            http.StatusInternalServerError,
	} {
		w := doRequest(refundsToPayRouter(nil, &stubRefundSettings{err: err}), "PUT", "/api/v1/sales-order-refund-settings",
			map[string]any{"routes": []map[string]any{{"route": "bol", "automatic": true}}})
		assert.Equal(t, code, w.Code, err.Error())
	}
	w = doRequest(refundsToPayRouter(nil, nil), "PUT", "/api/v1/sales-order-refund-settings", map[string]any{"routes": []map[string]any{}})
	assert.Equal(t, http.StatusInternalServerError, w.Code, "not wired")
}
