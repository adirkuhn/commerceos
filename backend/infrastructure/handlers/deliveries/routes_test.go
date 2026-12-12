package deliveries_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/deliveries"
)

const (
	orderA         = "0a7c2b1e-3d4f-4a5b-8c6d-7e8f9a0b1c2d"
	orderB         = "1b8d3c2f-4e5a-4b6c-9d7e-8f9a0b1c2d3e"
	routeCourierID = "2c9e4d3a-5f6b-4c7d-8e9f-a0b1c2d3e4f5"
)

type stubRouting struct {
	status  appdeliveries.RoutingStatus
	gotKey  string
	removed bool
	err     error
}

func (s *stubRouting) Status(context.Context) (*appdeliveries.RoutingStatus, error) {
	return &s.status, s.err
}
func (s *stubRouting) SetKey(_ context.Context, k string) error { s.gotKey = k; return s.err }
func (s *stubRouting) RemoveKey(context.Context) error          { s.removed = true; return s.err }

type stubRoutes struct {
	route      deliveriesDomain.Route
	filled     []string
	gotDate    time.Time
	gotCourier string
	err        error
}

func (s *stubRoutes) Plan(_ context.Context, d time.Time, c string) (*deliveriesDomain.Route, error) {
	s.gotDate, s.gotCourier = d, c
	if s.err != nil {
		return nil, s.err
	}
	return &s.route, nil
}

func (s *stubRoutes) UseDistances(_ context.Context, d time.Time, c string) (*appdeliveries.DistancesResult, error) {
	s.gotDate, s.gotCourier = d, c
	if s.err != nil {
		return nil, s.err
	}
	return &appdeliveries.DistancesResult{Route: &s.route, Filled: s.filled, Kept: []string{}}, nil
}

func m(v int) *int { return &v }

func plannedRoute() deliveriesDomain.Route {
	return deliveriesDomain.Route{
		CourierID:    routeCourierID,
		Stops:        []deliveriesDomain.RouteStop{{SalesOrderID: orderA, Number: "1001", LegMeters: m(2500)}},
		NotPlaced:    []deliveriesDomain.RouteStop{{SalesOrderID: orderB, Number: "1002"}},
		ReturnMeters: 3000,
	}
}

func TestDeliveryRouting(t *testing.T) {
	routing := &stubRouting{status: appdeliveries.RoutingStatus{Connected: true, Start: &appdeliveries.ShopAddress{Label: "Kerkstraat 2, 1000 AA Amsterdam, NL"}}}
	r := newRouter(t, handler.NewHandler(handler.UseCases{Routing: routing}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/routing", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"data":{"connected":true,"start":"Kerkstraat 2, 1000 AA Amsterdam, NL"}}`, w.Body.String())

	w = do(t, r, http.MethodPut, "/api/v1/deliveries/routing/key", `{"api_key":"abc"}`, true)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, "abc", routing.gotKey)

	w = do(t, r, http.MethodDelete, "/api/v1/deliveries/routing/key", "", true)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.True(t, routing.removed)
}

func TestDeliveryRouting_Errors(t *testing.T) {
	r := newRouter(t, handler.NewHandler(handler.UseCases{Routing: &stubRouting{}}))
	assert.Equal(t, http.StatusUnauthorized, do(t, r, http.MethodGet, "/api/v1/deliveries/routing", "", false).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, r, http.MethodPut, "/api/v1/deliveries/routing/key", `{"api_key":""}`, true).Code)

	forbidden := newRouter(t, handler.NewHandler(handler.UseCases{Routing: &stubRouting{err: deliveriesDomain.ErrSettingsForbidden}}))
	assert.Equal(t, http.StatusForbidden, do(t, forbidden, http.MethodPut, "/api/v1/deliveries/routing/key", `{"api_key":"k"}`, true).Code)
	assert.Equal(t, http.StatusForbidden, do(t, forbidden, http.MethodDelete, "/api/v1/deliveries/routing/key", "", true).Code)
}

func TestPlanDeliveryRoute(t *testing.T) {
	routes := &stubRoutes{route: plannedRoute()}
	r := newRouter(t, handler.NewHandler(handler.UseCases{Routes: routes}))

	w := do(t, r, http.MethodPost, "/api/v1/deliveries/routes/2026-12-12/plan", `{"courier_id":"`+routeCourierID+`"}`, true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, routeCourierID, routes.gotCourier)
	assert.Equal(t, "2026-12-12", routes.gotDate.Format(time.DateOnly))
	var body gendeliveries.DeliveryRouteResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Stops, 1)
	assert.Equal(t, 2.5, *body.Data.Stops[0].LegKm)
	assert.Equal(t, "1002", body.Data.NotPlaced[0].OrderNumber)
	assert.Equal(t, 5.5, body.Data.TotalKm)
	assert.Equal(t, 3.0, body.Data.ReturnKm)

	w = do(t, r, http.MethodPost, "/api/v1/deliveries/routes/2026-12-12/plan", `{}`, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "", routes.gotCourier, "no courier: the unassigned stops")
}

func TestPlanDeliveryRoute_Errors(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"not connected": {deliveriesDomain.ErrRoutingNotConnected, http.StatusConflict, "DELIVERY_ROUTING_NOT_CONNECTED"},
		"no shop":       {deliveriesDomain.ErrRouteNoStart, http.StatusConflict, "DELIVERY_ROUTE_NO_START"},
		"key refused":   {deliveriesDomain.ErrRoutingKeyInvalid, http.StatusBadGateway, "DELIVERY_ROUTING_KEY_INVALID"},
		"planner down":  {deliveriesDomain.ErrRoutingUnavailable, http.StatusBadGateway, "DELIVERY_ROUTING_UNAVAILABLE"},
		"needs courier": {deliveriesDomain.ErrRouteNeedsCourier, http.StatusUnprocessableEntity, "DELIVERY_ROUTE_NEEDS_COURIER"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRouter(t, handler.NewHandler(handler.UseCases{Routes: &stubRoutes{err: tc.err}}))
			w := do(t, r, http.MethodPost, "/api/v1/deliveries/routes/2026-12-12/plan", `{}`, true)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			assert.Contains(t, w.Body.String(), tc.code)
		})
	}
	r := newRouter(t, handler.NewHandler(handler.UseCases{Routes: &stubRoutes{}}))
	assert.Equal(t, http.StatusUnauthorized, do(t, r, http.MethodPost, "/api/v1/deliveries/routes/2026-12-12/plan", `{}`, false).Code)
	assert.Equal(t, http.StatusBadRequest, do(t, r, http.MethodPost, "/api/v1/deliveries/routes/not-a-date/plan", `{}`, true).Code)
}

func TestUseDeliveryRouteDistances(t *testing.T) {
	routes := &stubRoutes{route: plannedRoute(), filled: []string{orderA}}
	r := newRouter(t, handler.NewHandler(handler.UseCases{Routes: routes}))

	w := do(t, r, http.MethodPost, "/api/v1/deliveries/routes/2026-12-12/distances", `{"courier_id":"`+routeCourierID+`"}`, true)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body gendeliveries.DeliveryRouteDistancesResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Filled, 1)
	assert.Equal(t, orderA, body.Data.Filled[0].String())
	assert.Empty(t, body.Data.Kept)
	assert.Len(t, body.Data.Route.Stops, 1)

	assert.Equal(t, http.StatusBadRequest, do(t, r, http.MethodPost, "/api/v1/deliveries/routes/2026-12-12/distances", `{}`, true).Code, "courier required")
}
