package deliveries

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// dayLister is ListDayUseCase: a delivery day's stops in time-slot order.
type dayLister interface {
	Execute(ctx context.Context, date time.Time) (*deliveriesDomain.Day, error)
}

// RoutesUseCase plans a courier's delivery day with the shop's route
// planner: the stops in the best driving order from the shop and back,
// within their booked time ranges, and the km of each drive. Addresses are
// put on the map once and kept.
type RoutesUseCase struct {
	db          *gorm.DB
	day         dayLister
	assignments deliveriesDomain.AssignmentRepository
	payouts     deliveriesDomain.PayoutRepository
	keys        deliveriesDomain.RoutingKeyRepository
	shop        shopAddressSource
	places      deliveriesDomain.PlaceCache
	geocoder    deliveriesDomain.Geocoder
	planner     deliveriesDomain.RoutePlanner
	outbox      eventrecord.Enqueuer
	secret      string
	now         func() time.Time
}

func NewRoutesUseCase(db *gorm.DB, day dayLister, assignments deliveriesDomain.AssignmentRepository, payouts deliveriesDomain.PayoutRepository,
	keys deliveriesDomain.RoutingKeyRepository, shop shopAddressSource, places deliveriesDomain.PlaceCache, geocoder deliveriesDomain.Geocoder,
	planner deliveriesDomain.RoutePlanner, outbox eventrecord.Enqueuer, secret string, now func() time.Time) *RoutesUseCase {
	return &RoutesUseCase{db: db, day: day, assignments: assignments, payouts: payouts, keys: keys, shop: shop, places: places,
		geocoder: geocoder, planner: planner, outbox: outbox, secret: secret, now: now}
}

// Plan is the route of courierID's stops on date; courierID "" is the
// stops no courier has yet.
func (uc *RoutesUseCase) Plan(ctx context.Context, date time.Time, courierID string) (*deliveriesDomain.Route, error) {
	route, err := uc.plan(ctx, date, courierID)
	if err != nil {
		return nil, fmt.Errorf("planDeliveryRoute: %w", err)
	}
	return route, nil
}

// DistancesResult is a planned route and what it did to the courier's km:
// Filled got the route's km, Kept already had km (typed in) or were paid.
type DistancesResult struct {
	Route  *deliveriesDomain.Route
	Filled []string
	Kept   []string
}

// UseDistances plans courierID's route and gives each of its deliveries
// without km the km of the drive to it. Km typed in and paid deliveries
// are never changed.
func (uc *RoutesUseCase) UseDistances(ctx context.Context, date time.Time, courierID string) (*DistancesResult, error) {
	if courierID == "" {
		return nil, fmt.Errorf("useDeliveryRouteKm: %w", deliveriesDomain.ErrRouteNeedsCourier)
	}
	route, err := uc.plan(ctx, date, courierID)
	if err != nil {
		return nil, fmt.Errorf("useDeliveryRouteKm: %w", err)
	}
	result := &DistancesResult{Route: route}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		ids := make([]string, len(route.Stops))
		for i, s := range route.Stops {
			ids[i] = s.SalesOrderID
		}
		current, err := uc.assignments.ListForOrders(ctx, ids)
		if err != nil {
			return err
		}
		byOrder := make(map[string]deliveriesDomain.Assignment, len(current))
		for _, a := range current {
			byOrder[a.SalesOrderID] = a
		}
		paid, err := uc.payouts.PaidBy(ctx, ids)
		if err != nil {
			return err
		}
		for _, s := range route.Stops {
			a, ok := byOrder[s.SalesOrderID]
			if !ok || a.CourierID != courierID || s.LegMeters == nil {
				continue
			}
			if a.DistanceMeters != nil || paid[s.SalesOrderID] != "" {
				result.Kept = append(result.Kept, s.SalesOrderID)
				continue
			}
			if err := a.SetDistance(s.LegMeters); err != nil {
				return err
			}
			a.UpdatedAt = uc.now()
			if err := uc.assignments.Upsert(ctx, &a); err != nil {
				return err
			}
			if err := eventrecord.Record(ctx, uc.outbox, events.DeliveryAssignmentUpdated, s.SalesOrderID, eventrecord.NewChanges().
				Set("distance_meters", nil, a.DistanceMeters)); err != nil {
				return err
			}
			result.Filled = append(result.Filled, s.SalesOrderID)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("useDeliveryRouteKm: %w", err)
	}
	return result, nil
}

func (uc *RoutesUseCase) plan(ctx context.Context, date time.Time, courierID string) (*deliveriesDomain.Route, error) {
	day, err := uc.day.Execute(ctx, date)
	if err != nil {
		return nil, err
	}
	var (
		key   string
		start *ShopAddress
		stops []deliveriesDomain.RouteStop
	)
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if key, err = apiKey(ctx, uc.keys, uc.secret); err != nil {
			return err
		}
		if start, err = uc.shop.ShopAddress(ctx); err != nil {
			return err
		}
		stops, err = uc.courierStops(ctx, day, courierID)
		return err
	})
	if err != nil {
		return nil, err
	}
	route := &deliveriesDomain.Route{Date: day.Date, CourierID: courierID}
	if len(stops) == 0 {
		return route, nil
	}
	if start == nil {
		return nil, deliveriesDomain.ErrRouteNoStart
	}
	places := append([]deliveriesDomain.Place{start.Place}, placesOf(stops)...)
	points, err := uc.locate(ctx, places)
	if err != nil {
		return nil, err
	}
	home, ok := points[start.Place.Key()]
	if !ok {
		return nil, deliveriesDomain.ErrRouteNoStart
	}
	var placed []deliveriesDomain.RouteStop
	var jobs []deliveriesDomain.RouteJob
	for _, s := range stops {
		p, ok := points[s.Place.Key()]
		if !ok {
			route.NotPlaced = append(route.NotPlaced, s)
			continue
		}
		job := deliveriesDomain.RouteJob{Point: p}
		job.WindowFrom, job.WindowTo, job.HasWindow = deliveriesDomain.SlotWindow(s.SlotStart, s.SlotEnd)
		placed = append(placed, s)
		jobs = append(jobs, job)
	}
	if len(placed) == 0 {
		return route, nil
	}
	order, err := uc.planner.Order(ctx, key, home, jobs)
	if err != nil {
		return nil, err
	}
	order = withLeftOut(order, len(jobs))
	drive := []deliveriesDomain.Point{home}
	for _, i := range order {
		route.Stops = append(route.Stops, placed[i])
		drive = append(drive, jobs[i].Point)
	}
	legs, err := uc.planner.Legs(ctx, key, append(drive, home))
	if err != nil {
		return nil, err
	}
	if len(legs) != len(route.Stops)+1 {
		return nil, deliveriesDomain.ErrRoutingUnavailable
	}
	for i := range route.Stops {
		m := legs[i]
		route.Stops[i].LegMeters = &m
	}
	route.ReturnMeters = legs[len(legs)-1]
	return route, nil
}

// courierStops is the day's stops given to courierID ("" for those no
// courier has), in time-slot order.
func (uc *RoutesUseCase) courierStops(ctx context.Context, day *deliveriesDomain.Day, courierID string) ([]deliveriesDomain.RouteStop, error) {
	ids := make([]string, len(day.Stops))
	for i, s := range day.Stops {
		ids[i] = s.Order.ID
	}
	assigned, err := uc.assignments.ListForOrders(ctx, ids)
	if err != nil {
		return nil, err
	}
	courierOf := make(map[string]string, len(assigned))
	for _, a := range assigned {
		courierOf[a.SalesOrderID] = a.CourierID
	}
	var out []deliveriesDomain.RouteStop
	for _, s := range day.Stops {
		if courierOf[s.Order.ID] != courierID {
			continue
		}
		o := s.Order
		addr := o.Shipping
		stop := deliveriesDomain.RouteStop{SalesOrderID: o.ID, Number: o.Number,
			Place: deliveriesDomain.Place{Country: addr.Country, Postcode: addr.Postcode, Address1: addr.Address1, Address2: addr.Address2}}
		if d := o.LocalDelivery; d != nil {
			stop.SlotStart, stop.SlotEnd = d.Slot.Start, d.Slot.End
		}
		out = append(out, stop)
	}
	return out, nil
}

// locate puts the places on the map by building (Place.Key): kept ones
// from the cache, the rest asked of the geocoder and then kept. A place
// that can't be placed is left out of the result.
func (uc *RoutesUseCase) locate(ctx context.Context, places []deliveriesDomain.Place) (map[string]deliveriesDomain.Point, error) {
	var keys []string
	for _, p := range places {
		if k := p.Key(); k != "" {
			keys = append(keys, k)
		}
	}
	var points map[string]deliveriesDomain.Point
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		points, err = uc.places.Get(ctx, keys)
		return err
	})
	if err != nil {
		return nil, err
	}
	if points == nil {
		points = map[string]deliveriesDomain.Point{}
	}
	found := map[string]deliveriesDomain.Point{}
	for _, p := range places {
		k := p.Key()
		if k == "" {
			continue
		}
		if _, ok := points[k]; ok {
			continue
		}
		if _, ok := found[k]; ok {
			continue
		}
		pt, err := uc.geocoder.Locate(ctx, p)
		if errors.Is(err, deliveriesDomain.ErrPlaceNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", deliveriesDomain.ErrRoutingUnavailable, err)
		}
		found[k] = pt
	}
	if len(found) == 0 {
		return points, nil
	}
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		for k, pt := range found {
			if err := uc.places.Put(ctx, k, pt, uc.now()); err != nil {
				return err
			}
			points[k] = pt
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return points, nil
}

func placesOf(stops []deliveriesDomain.RouteStop) []deliveriesDomain.Place {
	out := make([]deliveriesDomain.Place, len(stops))
	for i, s := range stops {
		out[i] = s.Place
	}
	return out
}

// withLeftOut is the planner's order with the jobs it left out (or gave
// twice, or made up) fixed: each job once, the left-out ones last in their
// own order.
func withLeftOut(order []int, n int) []int {
	seen := make([]bool, n)
	out := make([]int, 0, n)
	for _, i := range order {
		if i >= 0 && i < n && !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	for i := 0; i < n; i++ {
		if !seen[i] {
			out = append(out, i)
		}
	}
	return out
}
