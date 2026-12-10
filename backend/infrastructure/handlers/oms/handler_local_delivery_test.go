package oms_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

func listRouter(list *stubListSalesOrders) *gin.Engine {
	return newTestRouter(list, &stubGetSalesOrder{}, &stubCreateSalesOrder{}, &stubUpdateSalesOrder{}, &stubDeleteSalesOrder{}, &stubLinkLineItemSKU{}, &stubRetryStockDecrement{}, &stubForceAcceptStock{})
}

func TestListSalesOrders_passesTheDeliveryDateRangeThrough(t *testing.T) {
	list := &stubListSalesOrders{out: &appoms.ListSalesOrdersResult{}}

	w := doRequest(listRouter(list), "GET", "/api/v1/sales-orders?delivery_from=2026-12-12&delivery_to=2026-12-19", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, list.gotInput.DeliveryFrom)
	require.NotNil(t, list.gotInput.DeliveryTo)
	assert.Equal(t, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), *list.gotInput.DeliveryFrom)
	assert.Equal(t, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), *list.gotInput.DeliveryTo)
}

func TestListSalesOrders_invalidDeliveryDateIsBadRequest(t *testing.T) {
	list := &stubListSalesOrders{out: &appoms.ListSalesOrdersResult{}}

	w := doRequest(listRouter(list), "GET", "/api/v1/sales-orders?delivery_from=12-12-2026", nil)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Nil(t, list.gotInput.DeliveryFrom)
}

func TestListSalesOrders_includesTheBookedLocalDelivery(t *testing.T) {
	confirmed := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)
	booked := omsDomain.SalesOrder{ID: "so-1", Status: omsDomain.SalesOrderStatusProcessing}
	booked.BookLocalDelivery(&omsDomain.LocalDelivery{
		Date: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), Slot: omsDomain.DeliverySlot{Start: "09:00", End: "22:00"}, PresenceConfirmedAt: &confirmed,
	})
	list := &stubListSalesOrders{out: &appoms.ListSalesOrdersResult{
		SalesOrders: []omsDomain.SalesOrder{booked, {ID: "so-2", Status: omsDomain.SalesOrderStatusProcessing}}, Total: 2,
	}}

	w := doRequest(listRouter(list), "GET", "/api/v1/sales-orders", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	body := w.Body.String()
	assert.Contains(t, body, `"local_delivery":{"date":"2026-12-12","presence_confirmed_at":"2026-12-08T14:05:00Z","slot_end":"22:00","slot_start":"09:00"}`)
	assert.Equal(t, 1, strings.Count(body, `"local_delivery"`), "a carrier order carries none")
}
