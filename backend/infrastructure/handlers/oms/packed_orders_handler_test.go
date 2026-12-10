package oms_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	genoms "github.com/adirkuhn/commerceos/api/oms"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

type stubListPackedOrders struct {
	out                *appoms.ListPackedOrdersResult
	err                error
	gotDay             string
	gotPage, gotPerPag int
}

func (s *stubListPackedOrders) Execute(_ context.Context, day string, page, perPage int) (*appoms.ListPackedOrdersResult, error) {
	s.gotDay, s.gotPage, s.gotPerPag = day, page, perPage
	if s.err != nil {
		return nil, s.err
	}
	return s.out, nil
}

func TestListPackedOrders_returnsTheDaysPackedOrdersWithLabels(t *testing.T) {
	packedAt := time.Date(2026, 12, 9, 14, 5, 0, 0, time.UTC)
	uc := &stubListPackedOrders{out: &appoms.ListPackedOrdersResult{Day: "2026-12-09", Total: 2, Orders: []appoms.PackedOrderView{
		{PackedOrder: omsDomain.PackedOrder{Order: omsDomain.SalesOrder{ID: "so-1", Number: "1001"}, PackedAt: packedAt, PackedBy: "ana"},
			Label: &appoms.PackedLabel{ShipmentID: "sh-1", Carrier: 1, Barcode: "3S123", TrackingURL: "https://t/3S123"}},
		{PackedOrder: omsDomain.PackedOrder{Order: omsDomain.SalesOrder{ID: "so-2", Number: "1002"}, PackedAt: packedAt, PackedBy: "bo"}},
	}}}
	r := routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(uc))

	w := doRequest(r, "GET", "/api/v1/packed-orders?day=2026-12-09&page=2&per_page=50", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "2026-12-09", uc.gotDay)
	assert.Equal(t, 2, uc.gotPage)
	assert.Equal(t, 50, uc.gotPerPag)
	var resp genoms.PackedOrdersResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	assert.Equal(t, "2026-12-09", resp.Data.Day.String())
	require.Len(t, resp.Data.Entries, 2)
	require.NotNil(t, resp.Data.Entries[0].SalesOrder.Number)
	assert.Equal(t, "1001", *resp.Data.Entries[0].SalesOrder.Number)
	assert.Equal(t, "ana", resp.Data.Entries[0].PackedBy)
	require.NotNil(t, resp.Data.Entries[0].Label)
	assert.Equal(t, "3S123", resp.Data.Entries[0].Label.Barcode)
	assert.Nil(t, resp.Data.Entries[1].Label)
}

func TestListPackedOrders_defaultsToTodayAndFirstPage(t *testing.T) {
	uc := &stubListPackedOrders{out: &appoms.ListPackedOrdersResult{Day: "2026-12-10"}}
	w := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(uc)), "GET", "/api/v1/packed-orders", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "", uc.gotDay)
	assert.Equal(t, 1, uc.gotPage)
	assert.Equal(t, 20, uc.gotPerPag)
	assert.Contains(t, w.Body.String(), `"entries":[]`)
}

func TestListPackedOrders_errors(t *testing.T) {
	bad := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(&stubListPackedOrders{})), "GET", "/api/v1/packed-orders?day=yesterday", nil)
	assert.Equal(t, http.StatusBadRequest, bad.Code, "not a date")

	invalid := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(&stubListPackedOrders{err: omsDomain.ErrPackedDayInvalid})), "GET", "/api/v1/packed-orders", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, invalid.Code)

	unwired := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler()), "GET", "/api/v1/packed-orders", nil)
	assert.Equal(t, http.StatusNotFound, unwired.Code)
}
