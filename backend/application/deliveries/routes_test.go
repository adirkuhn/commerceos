package deliveries_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/crypto"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type fakeDay struct{ day deliveriesDomain.Day }

func (f fakeDay) Execute(context.Context, time.Time) (*deliveriesDomain.Day, error) { return &f.day, nil }

type fakeGeocoder struct {
	points map[string]deliveriesDomain.Point // by postcode
	asked  []string
	err    error
}

func (f *fakeGeocoder) Locate(_ context.Context, p deliveriesDomain.Place) (deliveriesDomain.Point, error) {
	f.asked = append(f.asked, p.Postcode)
	if f.err != nil {
		return deliveriesDomain.Point{}, f.err
	}
	pt, ok := f.points[p.Postcode]
	if !ok {
		return deliveriesDomain.Point{}, deliveriesDomain.ErrPlaceNotFound
	}
	return pt, nil
}

type fakePlaceCache struct{ kept map[string]deliveriesDomain.Point }

func (f *fakePlaceCache) Get(_ context.Context, keys []string) (map[string]deliveriesDomain.Point, error) {
	out := map[string]deliveriesDomain.Point{}
	for _, k := range keys {
		if p, ok := f.kept[k]; ok {
			out[k] = p
		}
	}
	return out, nil
}

func (f *fakePlaceCache) Put(_ context.Context, key string, p deliveriesDomain.Point, _ time.Time) error {
	f.kept[key] = p
	return nil
}

type fakePlanner struct {
	order    []int // nil: the jobs as given
	gotKey   string
	gotStart deliveriesDomain.Point
	gotJobs  []deliveriesDomain.RouteJob
	gotLegs  []deliveriesDomain.Point
	err      error
}

func (f *fakePlanner) Order(_ context.Context, key string, start deliveriesDomain.Point, jobs []deliveriesDomain.RouteJob) ([]int, error) {
	f.gotKey, f.gotStart, f.gotJobs = key, start, jobs
	if f.err != nil {
		return nil, f.err
	}
	if f.order != nil {
		return f.order, nil
	}
	out := make([]int, len(jobs))
	for i := range out {
		out[i] = i
	}
	return out, nil
}

// Legs is 1000 m per leg, plus 100 m for each leg after the first.
func (f *fakePlanner) Legs(_ context.Context, _ string, points []deliveriesDomain.Point) ([]int, error) {
	f.gotLegs = points
	out := make([]int, len(points)-1)
	for i := range out {
		out[i] = 1000 + 100*i
	}
	return out, nil
}

var (
	shopPoint = deliveriesDomain.Point{Lon: 4.9, Lat: 52.37}
	pointA    = deliveriesDomain.Point{Lon: 4.8, Lat: 52.3}
	pointB    = deliveriesDomain.Point{Lon: 5.1, Lat: 52.1}
)

func stopOrder(id, number, postcode, slotStart, slotEnd string) deliveriesDomain.Stop {
	return deliveriesDomain.Stop{Order: omsDomain.SalesOrder{
		ID: id, Number: number,
		Shipping:      omsDomain.Address{Address1: "Straat 1", Postcode: postcode, Country: "NL"},
		LocalDelivery: &omsDomain.LocalDelivery{Date: day("2026-12-12"), Slot: omsDomain.DeliverySlot{Start: slotStart, End: slotEnd}},
	}}
}

type routesFixture struct {
	keys        *fakeRoutingKeys
	geocoder    *fakeGeocoder
	cache       *fakePlaceCache
	planner     *fakePlanner
	assignments *fakeAssignmentRepo
	payouts     *fakePayoutRepo
	outbox      *eventrecordtest.Outbox
	shop        fakeShop
	stops       []deliveriesDomain.Stop
}

func newRoutesFixture(t *testing.T) *routesFixture {
	encrypted, err := crypto.Encrypt(routingSecret, "ors-key")
	require.NoError(t, err)
	return &routesFixture{
		keys:     &fakeRoutingKeys{encrypted: encrypted},
		geocoder: &fakeGeocoder{points: map[string]deliveriesDomain.Point{"1000 AA": shopPoint, "1011 AA": pointA, "3511 BB": pointB}},
		cache:    &fakePlaceCache{kept: map[string]deliveriesDomain.Point{}},
		planner:  &fakePlanner{},
		assignments: newFakeAssignmentRepo(
			deliveriesDomain.Assignment{SalesOrderID: "so-a", CourierID: "c-1"},
			deliveriesDomain.Assignment{SalesOrderID: "so-b", CourierID: "c-1", DistanceMeters: intp(4200)},
			deliveriesDomain.Assignment{SalesOrderID: "so-other", CourierID: "c-2"},
		),
		payouts: newFakePayoutRepo(nil),
		outbox:  &eventrecordtest.Outbox{},
		shop:    shopAt(),
		stops: []deliveriesDomain.Stop{
			stopOrder("so-a", "1001", "1011 AA", "09:00", "12:00"),
			stopOrder("so-b", "1002", "3511 BB", "", ""),
			stopOrder("so-other", "1003", "1011 AA", "09:00", "12:00"),
			stopOrder("so-none", "1004", "1011 AA", "", ""),
		},
	}
}

func (f *routesFixture) uc(t *testing.T) *deliveries.RoutesUseCase {
	return deliveries.NewRoutesUseCase(newMockGormDB(t, 4), fakeDay{day: deliveriesDomain.NewDay(day("2026-12-12"), f.stops)},
		f.assignments, f.payouts, f.keys, f.shop, f.cache, f.geocoder, f.planner, f.outbox, routingSecret, clock)
}

func TestPlanRoute_TheCouriersStopsInTheOrderThePlannerGives(t *testing.T) {
	f := newRoutesFixture(t)
	f.planner.order = []int{1, 0}

	route, err := f.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")

	require.NoError(t, err)
	assert.Equal(t, "ors-key", f.planner.gotKey)
	assert.Equal(t, shopPoint, f.planner.gotStart)
	require.Len(t, f.planner.gotJobs, 2, "only this courier's stops")
	assert.Equal(t, deliveriesDomain.RouteJob{Point: pointA, WindowFrom: 9 * 3600, WindowTo: 12 * 3600, HasWindow: true}, f.planner.gotJobs[0])
	assert.False(t, f.planner.gotJobs[1].HasWindow, "no time range booked")

	require.Len(t, route.Stops, 2)
	assert.Equal(t, "so-b", route.Stops[0].SalesOrderID)
	assert.Equal(t, "so-a", route.Stops[1].SalesOrderID)
	assert.Equal(t, []deliveriesDomain.Point{shopPoint, pointB, pointA, shopPoint}, f.planner.gotLegs, "from the shop and back")
	assert.Equal(t, 1000, *route.Stops[0].LegMeters)
	assert.Equal(t, 1100, *route.Stops[1].LegMeters)
	assert.Equal(t, 1200, route.ReturnMeters)
	assert.Equal(t, 3300, route.TotalMeters())
	assert.Equal(t, shopPoint, f.cache.kept["NL|1000AA|2"], "placed buildings are kept")
	assert.Len(t, f.cache.kept, 3)
}

func TestPlanRoute_KeptPlacesAreNotLookedUpAgain(t *testing.T) {
	f := newRoutesFixture(t)
	f.cache.kept["NL|1011AA|1"] = pointA

	_, err := f.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"1000 AA", "3511 BB"}, f.geocoder.asked)
}

func TestPlanRoute_StopsWithoutACourierHaveTheirOwnRoute(t *testing.T) {
	f := newRoutesFixture(t)

	route, err := f.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "")

	require.NoError(t, err)
	require.Len(t, route.Stops, 1)
	assert.Equal(t, "so-none", route.Stops[0].SalesOrderID)
}

func TestPlanRoute_AddressesThatCantBePlacedComeLast(t *testing.T) {
	f := newRoutesFixture(t)
	f.stops[1].Order.Shipping = omsDomain.Address{Address1: "Rue 4", Postcode: "1000", Country: "BE"}

	route, err := f.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")

	require.NoError(t, err)
	require.Len(t, route.Stops, 1)
	require.Len(t, route.NotPlaced, 1)
	assert.Equal(t, "so-b", route.NotPlaced[0].SalesOrderID)
	assert.Nil(t, route.NotPlaced[0].LegMeters)
}

func TestPlanRoute_StopsThePlannerLeavesOutAreDrivenLast(t *testing.T) {
	f := newRoutesFixture(t)
	f.planner.order = []int{1}

	route, err := f.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")

	require.NoError(t, err)
	require.Len(t, route.Stops, 2)
	assert.Equal(t, "so-b", route.Stops[0].SalesOrderID)
	assert.Equal(t, "so-a", route.Stops[1].SalesOrderID)
}

func TestPlanRoute_Errors(t *testing.T) {
	notConnected := newRoutesFixture(t)
	notConnected.keys.encrypted = ""
	_, err := notConnected.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")
	assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingNotConnected)

	noShop := newRoutesFixture(t)
	noShop.shop = fakeShop{}
	_, err = noShop.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")
	assert.ErrorIs(t, err, deliveriesDomain.ErrRouteNoStart)

	shopNotPlaced := newRoutesFixture(t)
	delete(shopNotPlaced.geocoder.points, "1000 AA")
	_, err = shopNotPlaced.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")
	assert.ErrorIs(t, err, deliveriesDomain.ErrRouteNoStart)

	refused := newRoutesFixture(t)
	refused.planner.err = deliveriesDomain.ErrRoutingKeyInvalid
	_, err = refused.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")
	assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingKeyInvalid)

	down := newRoutesFixture(t)
	down.geocoder.err = errors.New("pdok down")
	_, err = down.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")
	assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingUnavailable)
}

func TestPlanRoute_NoStopsNeedsNoPlanner(t *testing.T) {
	f := newRoutesFixture(t)

	route, err := f.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-unknown")

	require.NoError(t, err)
	assert.Empty(t, route.Stops)
	assert.Nil(t, f.planner.gotJobs)
}

func TestUseRouteKm_FillsOnlyTheKmNotTypedIn(t *testing.T) {
	f := newRoutesFixture(t)

	res, err := f.uc(t).UseDistances(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")

	require.NoError(t, err)
	assert.Equal(t, []string{"so-a"}, res.Filled)
	assert.Equal(t, []string{"so-b"}, res.Kept)
	assert.Equal(t, 1000, *f.assignments.byOrder["so-a"].DistanceMeters)
	assert.Equal(t, 4200, *f.assignments.byOrder["so-b"].DistanceMeters, "typed-in km stay")
	e, err := f.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "deliveries.assignment.updated", e.Subject)
	assert.Equal(t, "so-a", e.Payload["entity_id"])
}

func TestUseRouteKm_APaidDeliveryKeepsItsKm(t *testing.T) {
	f := newRoutesFixture(t)
	f.payouts = newFakePayoutRepo(map[string]string{"so-a": "p-1"})

	res, err := f.uc(t).UseDistances(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")

	require.NoError(t, err)
	assert.Empty(t, res.Filled)
	assert.ElementsMatch(t, []string{"so-a", "so-b"}, res.Kept)
	assert.Nil(t, f.assignments.byOrder["so-a"].DistanceMeters)
	assert.Empty(t, f.outbox.Subjects())
}

func TestUseRouteKm_NeedsACourier(t *testing.T) {
	f := newRoutesFixture(t)
	_, err := f.uc(t).UseDistances(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "")
	assert.ErrorIs(t, err, deliveriesDomain.ErrRouteNeedsCourier)
}

func TestPlanRoute_AnOrderAssignedWithoutAnAppointmentIsDrivenWithoutAWindow(t *testing.T) {
	f := newRoutesFixture(t)
	f.stops = append(f.stops, deliveriesDomain.Stop{Order: omsDomain.SalesOrder{
		ID: "so-manual", Number: "1005", Shipping: omsDomain.Address{Address1: "Straat 9", Postcode: "3511 BB", Country: "NL"},
	}})
	f.assignments.byOrder["so-manual"] = deliveriesDomain.Assignment{SalesOrderID: "so-manual", CourierID: "c-1", DeliveryDate: day("2026-12-12")}

	route, err := f.uc(t).Plan(ctxAs(tenant.RoleCustomerUser), day("2026-12-12"), "c-1")

	require.NoError(t, err)
	require.Len(t, f.planner.gotJobs, 3)
	assert.Equal(t, deliveriesDomain.RouteJob{Point: pointB}, f.planner.gotJobs[2], "no appointment: no time window")
	ids := []string{}
	for _, s := range route.Stops {
		ids = append(ids, s.SalesOrderID)
	}
	assert.Contains(t, ids, "so-manual")
}
