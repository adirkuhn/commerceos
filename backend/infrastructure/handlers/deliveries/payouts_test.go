package deliveries_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gendeliveries "github.com/adirkuhn/commerceos/api/deliveries"
	appdeliveries "github.com/adirkuhn/commerceos/application/deliveries"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	handler "github.com/adirkuhn/commerceos/infrastructure/handlers/deliveries"
)

const (
	courierID = "0b9f2c34-5d6e-4f70-8a91-b2c3d4e5f607"
	soID   = "1c2d3e4f-5a6b-4c7d-8e9f-0a1b2c3d4e5f"
	so2ID  = "2d3e4f5a-6b7c-4d8e-9f0a-1b2c3d4e5f60"
	payoutID  = "3e4f5a6b-7c8d-4e9f-8a1b-2c3d4e5f6071"
)

func jan() *deliveriesDomain.Courier {
	return &deliveriesDomain.Courier{
		ID: courierID, Name: "Jan", Kind: deliveriesDomain.CourierPerson, CurrencyCode: "EUR", VATRateBasisPoints: 2100,
		DefaultRate: deliveriesDomain.Rate{FixedMinor: 500},
		MethodRates: map[string]deliveriesDomain.Rate{"own_van": {FixedMinor: 300, PerKmMinor: 40}, "bike": {FixedMinor: 200}},
		Active:      true,
	}
}

type stubCouriers struct {
	err     error
	created deliveriesDomain.CourierInput
	deleted string
}

func (s *stubCouriers) List(context.Context) ([]deliveriesDomain.Courier, error) {
	return []deliveriesDomain.Courier{*jan()}, s.err
}
func (s *stubCouriers) Get(context.Context, string) (*deliveriesDomain.Courier, error) {
	if s.err != nil {
		return nil, s.err
	}
	return jan(), nil
}
func (s *stubCouriers) Create(_ context.Context, in deliveriesDomain.CourierInput) (*deliveriesDomain.Courier, error) {
	s.created = in
	if s.err != nil {
		return nil, s.err
	}
	return jan(), nil
}
func (s *stubCouriers) Update(_ context.Context, _ string, in deliveriesDomain.CourierInput) (*deliveriesDomain.Courier, error) {
	s.created = in
	if s.err != nil {
		return nil, s.err
	}
	return jan(), nil
}
func (s *stubCouriers) Delete(_ context.Context, id string) error { s.deleted = id; return s.err }

type stubAssignments struct {
	err     error
	assign  appdeliveries.AssignInput
	update  appdeliveries.UpdateAssignmentInput
	removed []string
}

func assignmentOf(id string) deliveriesDomain.Assignment {
	m := 12_500
	return deliveriesDomain.Assignment{SalesOrderID: id, CourierID: courierID, DeliveryDate: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), DistanceMeters: &m, OrderNumber: "1001", ShippingMethod: "own_van"}
}

func (s *stubAssignments) Assign(_ context.Context, in appdeliveries.AssignInput) (*appdeliveries.AssignResult, error) {
	s.assign = in
	if s.err != nil {
		return nil, s.err
	}
	return &appdeliveries.AssignResult{
		Assigned: []deliveriesDomain.Assignment{assignmentOf(soID)},
		Skipped:  []appdeliveries.SkippedOrder{{SalesOrderID: so2ID, Err: deliveriesDomain.ErrAssignmentPaid}},
	}, nil
}
func (s *stubAssignments) Unassign(_ context.Context, ids []string) ([]appdeliveries.SkippedOrder, error) {
	s.removed = ids
	return nil, s.err
}
func (s *stubAssignments) Update(_ context.Context, _ string, in appdeliveries.UpdateAssignmentInput) (*deliveriesDomain.Assignment, error) {
	s.update = in
	if s.err != nil {
		return nil, s.err
	}
	a := assignmentOf(soID)
	return &a, nil
}
func (s *stubAssignments) ForOrders(context.Context, []string) ([]deliveriesDomain.Assignment, error) {
	return []deliveriesDomain.Assignment{assignmentOf(soID)}, s.err
}

type stubPayouts struct {
	err error
	pay appdeliveries.PayInput
}

func payout() *deliveriesDomain.Payout {
	return &deliveriesDomain.Payout{ID: payoutID, CourierID: courierID, CourierName: "Jan", CurrencyCode: "EUR",
		Totals: deliveriesDomain.Totals{SubtotalMinor: 1000, VATMinor: 210, TotalMinor: 1210}, Status: deliveriesDomain.PayoutPaid,
		Lines: []deliveriesDomain.PayoutLine{{SalesOrderID: soID, OrderNumber: "1001", AmountMinor: 1000}}}
}

func (s *stubPayouts) Statement(context.Context, string, time.Time, time.Time) (*deliveriesDomain.Statement, error) {
	if s.err != nil {
		return nil, s.err
	}
	st := deliveriesDomain.NewStatement(jan(), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		[]deliveriesDomain.Assignment{assignmentOf(soID), {SalesOrderID: so2ID, CourierID: courierID, ShippingMethod: "own_van", OrderNumber: "1002"}},
		map[string]string{so2ID: payoutID})
	return &st, nil
}
func (s *stubPayouts) Pay(_ context.Context, in appdeliveries.PayInput) (*deliveriesDomain.Payout, error) {
	s.pay = in
	if s.err != nil {
		return nil, s.err
	}
	return payout(), nil
}
func (s *stubPayouts) List(context.Context, string) ([]deliveriesDomain.Payout, error) {
	return []deliveriesDomain.Payout{*payout()}, s.err
}
func (s *stubPayouts) Get(context.Context, string) (*deliveriesDomain.Payout, error) {
	if s.err != nil {
		return nil, s.err
	}
	return payout(), nil
}
func (s *stubPayouts) Void(context.Context, string) (*deliveriesDomain.Payout, error) {
	if s.err != nil {
		return nil, s.err
	}
	p := payout()
	p.Status = deliveriesDomain.PayoutVoided
	return p, nil
}

func mustUUID(s string) uuid.UUID { return uuid.MustParse(s) }

func payoutsHandler(c *stubCouriers, a *stubAssignments, p *stubPayouts) *handler.Handler {
	return handler.NewHandler(handler.UseCases{Couriers: c, Assignments: a, Payouts: p})
}

const courierBody = `{"name":"Jan","kind":"person","email":"","phone":"","active":true,"currency_code":"EUR","vat_rate_basis_points":2100,
	"default_rate":{"fixed_minor":500,"per_km_minor":0},"method_rates":[{"shipping_method":"own_van","fixed_minor":300,"per_km_minor":40}]}`

func TestCourierRoutes(t *testing.T) {
	couriers := &stubCouriers{}
	r := newRouter(t, payoutsHandler(couriers, &stubAssignments{}, &stubPayouts{}))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/couriers", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var list gendeliveries.CourierListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data, 1)
	assert.Equal(t, []gendeliveries.MethodRate{{ShippingMethod: "bike", FixedMinor: 200}, {ShippingMethod: "own_van", FixedMinor: 300, PerKmMinor: 40}}, list.Data[0].MethodRates, "sorted by method")

	w = do(t, r, http.MethodPost, "/api/v1/deliveries/couriers", courierBody, true)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, deliveriesDomain.Rate{FixedMinor: 300, PerKmMinor: 40}, couriers.created.MethodRates["own_van"])
	assert.Equal(t, deliveriesDomain.CourierPerson, couriers.created.Kind)

	w = do(t, r, http.MethodPut, "/api/v1/deliveries/couriers/"+courierID, courierBody, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = do(t, r, http.MethodGet, "/api/v1/deliveries/couriers/"+courierID, "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = do(t, r, http.MethodDelete, "/api/v1/deliveries/couriers/"+courierID, "", true)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, courierID, couriers.deleted)
}

func TestCourierRoutes_Errors(t *testing.T) {
	cases := []struct {
		name, method, path, body string
		token                    bool
		err                      error
		status                   int
		code                     string
	}{
		{"no token", http.MethodGet, "/api/v1/deliveries/couriers", "", false, nil, http.StatusUnauthorized, ""},
		{"not an admin", http.MethodPost, "/api/v1/deliveries/couriers", courierBody, true, deliveriesDomain.ErrCourierForbidden, http.StatusForbidden, "COURIER_FORBIDDEN"},
		{"invalid by the domain", http.MethodPost, "/api/v1/deliveries/couriers", courierBody, true, deliveriesDomain.ErrCourierInvalidRate, http.StatusUnprocessableEntity, "COURIER_INVALID_RATE"},
		{"unknown field", http.MethodPost, "/api/v1/deliveries/couriers", `{"name":"x","bogus":1}`, true, nil, http.StatusBadRequest, ""},
		{"unknown courier", http.MethodGet, "/api/v1/deliveries/couriers/" + courierID, "", true, deliveriesDomain.ErrCourierNotFound, http.StatusNotFound, "COURIER_NOT_FOUND"},
		{"in use", http.MethodDelete, "/api/v1/deliveries/couriers/" + courierID, "", true, deliveriesDomain.ErrCourierInUse, http.StatusConflict, "COURIER_IN_USE"},
		{"unexpected", http.MethodGet, "/api/v1/deliveries/couriers", "", true, fmt.Errorf("db down"), http.StatusInternalServerError, "INTERNAL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRouter(t, payoutsHandler(&stubCouriers{err: tc.err}, &stubAssignments{}, &stubPayouts{}))
			w := do(t, r, tc.method, tc.path, tc.body, tc.token)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.code != "" {
				assert.Contains(t, w.Body.String(), tc.code)
			}
		})
	}
}

func TestAssignmentRoutes(t *testing.T) {
	a := &stubAssignments{}
	r := newRouter(t, payoutsHandler(&stubCouriers{}, a, &stubPayouts{}))

	w := do(t, r, http.MethodPost, "/api/v1/deliveries/assignments",
		fmt.Sprintf(`{"sales_order_ids":[%q,%q],"courier_id":%q,"delivery_date":"2026-12-13"}`, soID, so2ID, courierID), true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{soID, so2ID}, a.assign.SalesOrderIDs)
	require.NotNil(t, a.assign.DeliveryDate)
	assert.Equal(t, "2026-12-13", a.assign.DeliveryDate.Format(time.DateOnly))
	var assigned gendeliveries.AssignDeliveriesResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &assigned))
	require.Len(t, assigned.Data.Assigned, 1)
	assert.InDelta(t, 12.5, *assigned.Data.Assigned[0].DistanceKm, 0.0001)
	assert.Equal(t, []gendeliveries.SkippedOrder{{SalesOrderId: mustUUID(so2ID), Code: "DELIVERY_ASSIGNMENT_PAID"}}, assigned.Data.Skipped)

	w = do(t, r, http.MethodPatch, "/api/v1/deliveries/assignments/"+soID, `{"distance_km":7.25}`, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 7250, *a.update.DistanceMeters)
	w = do(t, r, http.MethodPatch, "/api/v1/deliveries/assignments/"+soID, `{"clear_distance":true}`, true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, a.update.ClearDistance)

	w = do(t, r, http.MethodPost, "/api/v1/deliveries/assignments/remove", fmt.Sprintf(`{"sales_order_ids":[%q]}`, soID), true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{soID}, a.removed)

	w = do(t, r, http.MethodGet, "/api/v1/deliveries/assignments?sales_order_id="+soID+"&sales_order_id="+so2ID, "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestAssignmentRoutes_Errors(t *testing.T) {
	cases := []struct {
		name, method, path, body string
		err                      error
		status                   int
	}{
		{"paid", http.MethodPatch, "/api/v1/deliveries/assignments/" + soID, `{"distance_km":1}`, deliveriesDomain.ErrAssignmentPaid, http.StatusConflict},
		{"not assigned", http.MethodPatch, "/api/v1/deliveries/assignments/" + soID, `{"distance_km":1}`, deliveriesDomain.ErrAssignmentNotFound, http.StatusNotFound},
		{"negative km", http.MethodPatch, "/api/v1/deliveries/assignments/" + soID, `{"distance_km":-1}`, nil, http.StatusBadRequest},
		{"archived courier", http.MethodPost, "/api/v1/deliveries/assignments", fmt.Sprintf(`{"sales_order_ids":[%q],"courier_id":%q}`, soID, courierID), deliveriesDomain.ErrAssignmentCourierArchived, http.StatusUnprocessableEntity},
		{"no orders", http.MethodPost, "/api/v1/deliveries/assignments", fmt.Sprintf(`{"sales_order_ids":[],"courier_id":%q}`, courierID), nil, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRouter(t, payoutsHandler(&stubCouriers{}, &stubAssignments{err: tc.err}, &stubPayouts{}))
			w := do(t, r, tc.method, tc.path, tc.body, true)
			require.Equal(t, tc.status, w.Code, w.Body.String())
		})
	}
}

func TestStatementAndPayoutRoutes(t *testing.T) {
	p := &stubPayouts{}
	r := newRouter(t, payoutsHandler(&stubCouriers{}, &stubAssignments{}, p))

	w := do(t, r, http.MethodGet, "/api/v1/deliveries/couriers/"+courierID+"/statement?from=2026-12-01&to=2026-12-31", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var st gendeliveries.CourierStatementResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &st))
	require.Len(t, st.Data.Lines, 2)
	assert.Equal(t, "1001", st.Data.Lines[1].OrderNumber)
	assert.Equal(t, int64(800), st.Data.Lines[1].AmountMinor, "own_van 300 + 12.5km x 40")
	assert.NotNil(t, st.Data.Lines[0].PayoutId, "the paid one names its payout")
	assert.Equal(t, gendeliveries.Totals{SubtotalMinor: 800, VatMinor: 168, TotalMinor: 968}, st.Data.Unpaid)

	w = do(t, r, http.MethodGet, "/api/v1/deliveries/couriers/"+courierID+"/statement?from=2026-12-31&to=2026-12-01", "", true)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())

	w = do(t, r, http.MethodPost, "/api/v1/deliveries/payouts",
		fmt.Sprintf(`{"courier_id":%q,"from":"2026-12-01","to":"2026-12-31","sales_order_ids":[%q],"invoice_reference":"INV-12"}`, courierID, soID), true)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.Equal(t, "INV-12", p.pay.InvoiceReference)
	assert.Equal(t, []string{soID}, p.pay.SalesOrderIDs)

	w = do(t, r, http.MethodGet, "/api/v1/deliveries/couriers/"+courierID+"/payouts", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = do(t, r, http.MethodGet, "/api/v1/deliveries/payouts/"+payoutID, "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w = do(t, r, http.MethodPost, "/api/v1/deliveries/payouts/"+payoutID+"/void", "", true)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"status":"voided"`)
}

func TestPayoutRoutes_Errors(t *testing.T) {
	payBody := fmt.Sprintf(`{"courier_id":%q,"from":"2026-12-01","to":"2026-12-31","sales_order_ids":[%q]}`, courierID, soID)
	cases := []struct {
		name, method, path, body string
		err                      error
		status                   int
	}{
		{"paid twice", http.MethodPost, "/api/v1/deliveries/payouts", payBody, deliveriesDomain.ErrPayoutAlreadyPaid, http.StatusConflict},
		{"km missing", http.MethodPost, "/api/v1/deliveries/payouts", payBody, deliveriesDomain.ErrPayoutNeedsKm, http.StatusUnprocessableEntity},
		{"not an admin", http.MethodPost, "/api/v1/deliveries/payouts", payBody, deliveriesDomain.ErrCourierForbidden, http.StatusForbidden},
		{"voided twice", http.MethodPost, "/api/v1/deliveries/payouts/" + payoutID + "/void", "", deliveriesDomain.ErrPayoutAlreadyVoided, http.StatusConflict},
		{"unknown payout", http.MethodGet, "/api/v1/deliveries/payouts/" + payoutID, "", deliveriesDomain.ErrPayoutNotFound, http.StatusNotFound},
		{"statement unknown courier", http.MethodGet, "/api/v1/deliveries/couriers/" + courierID + "/statement?from=2026-12-01&to=2026-12-31", "", deliveriesDomain.ErrCourierNotFound, http.StatusNotFound},
		{"statement without period", http.MethodGet, "/api/v1/deliveries/couriers/" + courierID + "/statement", "", nil, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRouter(t, payoutsHandler(&stubCouriers{}, &stubAssignments{}, &stubPayouts{err: tc.err}))
			w := do(t, r, tc.method, tc.path, tc.body, true)
			require.Equal(t, tc.status, w.Code, w.Body.String())
		})
	}
}
