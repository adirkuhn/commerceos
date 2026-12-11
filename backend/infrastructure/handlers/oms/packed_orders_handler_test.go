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
	out *appoms.ListPackedOrdersResult
	err error
	got appoms.ListPackedOrdersInput
}

func (s *stubListPackedOrders) Execute(_ context.Context, in appoms.ListPackedOrdersInput) (*appoms.ListPackedOrdersResult, error) {
	s.got = in
	if s.err != nil {
		return nil, s.err
	}
	return s.out, nil
}

func TestListPackedOrders_returnsTheDaysPackedOrdersWithLabels(t *testing.T) {
	packedAt := time.Date(2026, 12, 9, 14, 5, 0, 0, time.UTC)
	uc := &stubListPackedOrders{out: &appoms.ListPackedOrdersResult{From: "2026-12-08", To: "2026-12-09", Total: 2, Orders: []appoms.PackedOrderView{
		{PackedOrder: omsDomain.PackedOrder{Order: omsDomain.SalesOrder{ID: "so-1", Number: "1001"}, PackedAt: packedAt, PackedBy: "ana", SessionID: "44444444-4444-4444-4444-444444444444"},
			Label: &appoms.PackedLabel{ShipmentID: "sh-1", Carrier: 1, Barcode: "3S123", TrackingURL: "https://t/3S123"}},
		{PackedOrder: omsDomain.PackedOrder{Order: omsDomain.SalesOrder{ID: "so-2", Number: "1002"}, PackedAt: packedAt, PackedBy: "bo", SessionID: "55555555-5555-5555-5555-555555555555"}},
	}}}
	r := routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(uc))

	w := doRequest(r, "GET", "/api/v1/packed-orders?from=2026-12-08&to=2026-12-09&view=frozen&q=ana&page=2&per_page=50", nil)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, appoms.ListPackedOrdersInput{From: "2026-12-08", To: "2026-12-09", View: omsDomain.QueueViewFrozen, Search: "ana", Page: 2, PerPage: 50}, uc.got)
	var resp genoms.PackedOrdersResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotNil(t, resp.Data)
	assert.Equal(t, "2026-12-08", resp.Data.From.String())
	assert.Equal(t, "2026-12-09", resp.Data.To.String())
	assert.Equal(t, "44444444-4444-4444-4444-444444444444", resp.Data.Entries[0].PackingSessionId.String())
	require.Len(t, resp.Data.Entries, 2)
	require.NotNil(t, resp.Data.Entries[0].SalesOrder.Number)
	assert.Equal(t, "1001", *resp.Data.Entries[0].SalesOrder.Number)
	assert.Equal(t, "ana", resp.Data.Entries[0].PackedBy)
	require.NotNil(t, resp.Data.Entries[0].Label)
	assert.Equal(t, "3S123", resp.Data.Entries[0].Label.Barcode)
	assert.Nil(t, resp.Data.Entries[1].Label)
}

func TestListPackedOrders_defaultsToTodayAndFirstPage(t *testing.T) {
	uc := &stubListPackedOrders{out: &appoms.ListPackedOrdersResult{From: "2026-12-10", To: "2026-12-10"}}
	w := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(uc)), "GET", "/api/v1/packed-orders", nil)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, appoms.ListPackedOrdersInput{View: omsDomain.QueueViewAll, Page: 1, PerPage: 20}, uc.got)
	assert.Contains(t, w.Body.String(), `"entries":[]`)
}

func TestListPackedOrders_errors(t *testing.T) {
	bad := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(&stubListPackedOrders{})), "GET", "/api/v1/packed-orders?from=yesterday", nil)
	assert.Equal(t, http.StatusBadRequest, bad.Code, "not a date")

	invalid := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(&stubListPackedOrders{err: omsDomain.ErrPackedDayInvalid})), "GET", "/api/v1/packed-orders", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, invalid.Code)

	badView := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler().WithPackedOrders(&stubListPackedOrders{})), "GET", "/api/v1/packed-orders?view=chilled", nil)
	assert.Equal(t, http.StatusUnprocessableEntity, badView.Code, "not one of the views")

	unwired := doRequest(routerFor(middleware.RoleCustomerUser, newTestHandler()), "GET", "/api/v1/packed-orders", nil)
	assert.Equal(t, http.StatusNotFound, unwired.Code)
}
