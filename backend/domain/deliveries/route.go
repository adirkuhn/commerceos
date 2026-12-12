package deliveries

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrRoutingNotConnected: no route planner key is saved, so stops stay
	// in time-slot order and no km are planned.
	ErrRoutingNotConnected = errs.New("DELIVERY_ROUTING_NOT_CONNECTED", "connect a route planner to plan routes")
	// ErrRoutingKeyInvalid: the route planner refused the saved key.
	ErrRoutingKeyInvalid = errs.New("DELIVERY_ROUTING_KEY_INVALID", "the route planner refused the API key")
	// ErrRoutingKeyRequired: an empty key was given to save.
	ErrRoutingKeyRequired = errs.New("DELIVERY_ROUTING_KEY_REQUIRED", "enter the route planner's API key")
	// ErrRoutingUnavailable: the route planner could not be reached or gave
	// no route.
	ErrRoutingUnavailable = errs.New("DELIVERY_ROUTING_UNAVAILABLE", "the route planner is not available; try again later")
	// ErrRouteNoStart: the shop's own address can't be placed, so a route
	// has nowhere to start.
	ErrRouteNoStart = errs.New("DELIVERY_ROUTE_NO_START", "the shop's address can't be placed on the map; check the sender address")
	// ErrPlaceNotFound: an address can't be placed on the map (not in the
	// Netherlands, or not in the address register).
	ErrPlaceNotFound = errs.New("DELIVERY_PLACE_NOT_FOUND", "the address can't be placed on the map")
)

// Point is a place on the map in WGS84 degrees.
type Point struct {
	Lon float64
	Lat float64
}

// Place is an address to put on the map.
type Place struct {
	Country  string
	Postcode string
	Address1 string
	Address2 string
}

var leadingNumber = regexp.MustCompile(`^(\d+)`)

// HouseNumber is the house number of an address line: the last number
// after the street (its suffix left off), else the number the second line
// starts with; empty when there is none.
func HouseNumber(address1, address2 string) string {
	words := strings.Fields(address1)
	for i := len(words) - 1; i > 0; i-- {
		if m := leadingNumber.FindStringSubmatch(words[i]); m != nil {
			return m[1]
		}
	}
	if m := leadingNumber.FindStringSubmatch(strings.TrimSpace(address2)); m != nil {
		return m[1]
	}
	return ""
}

// Key is the building a place is: country, postcode and house number, the
// way coordinates are looked up and kept. Empty when the place has no
// postcode or number to look up.
func (p Place) Key() string {
	postcode := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(p.Postcode), " ", ""))
	number := HouseNumber(p.Address1, p.Address2)
	if postcode == "" || number == "" {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(p.Country)) + "|" + postcode + "|" + number
}

// HHMM parses "HH:MM" into seconds after midnight.
func hhmm(s string) (int, bool) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, false
	}
	return t.Hour()*3600 + t.Minute()*60, true
}

// SlotWindow is a booked time range as seconds after midnight; ok is false
// when no full range was booked.
func SlotWindow(start, end string) (from, to int, ok bool) {
	from, okFrom := hhmm(start)
	to, okTo := hhmm(end)
	if !okFrom || !okTo || to <= from {
		return 0, 0, false
	}
	return from, to, true
}

// Geocoder puts an address on the map. It returns ErrPlaceNotFound for an
// address it can't place.
type Geocoder interface {
	Locate(ctx context.Context, p Place) (Point, error)
}

// PlaceCache keeps the coordinates of buildings already placed, by
// Place.Key. Get returns ok false for a building not kept yet.
type PlaceCache interface {
	Get(ctx context.Context, keys []string) (map[string]Point, error)
	Put(ctx context.Context, key string, p Point, at time.Time) error
}

// RouteJob is one stop for the route planner: where, and the time range
// (seconds after midnight) it must be reached in, if any.
type RouteJob struct {
	Point      Point
	WindowFrom int
	WindowTo   int
	HasWindow  bool
}

// RoutePlanner plans driving routes with the shop's own key.
type RoutePlanner interface {
	// Order is the order to visit jobs in, starting and ending at start:
	// indexes into jobs. Jobs it could not fit are left out.
	Order(ctx context.Context, key string, start Point, jobs []RouteJob) ([]int, error)
	// Legs is the driving distance in meters from each point to the next:
	// len(points)-1 values.
	Legs(ctx context.Context, key string, points []Point) ([]int, error)
}

// RoutingKeyRepository keeps the tenant's encrypted route planner key.
// Get returns "" when none is saved.
type RoutingKeyRepository interface {
	Get(ctx context.Context) (string, error)
	Set(ctx context.Context, encrypted string, at time.Time) error
	Delete(ctx context.Context) error
}

// ErrRouteNeedsCourier: km are only filled in for one courier's route.
var ErrRouteNeedsCourier = errs.New("DELIVERY_ROUTE_NEEDS_COURIER", "pick a courier to use the route's km")

// RouteStop is one order on a planned route. LegMeters is the drive to it
// from the stop before (the shop, for the first); nil when not placed.
type RouteStop struct {
	SalesOrderID string
	Number       string
	Place        Place
	SlotStart    string
	SlotEnd      string
	LegMeters    *int
}

// Route is one courier's day: the stops in driving order from the shop and
// back (ReturnMeters, the drive home), and the stops that could not be put
// on the map, in time-slot order.
type Route struct {
	Date         time.Time
	CourierID    string
	Stops        []RouteStop
	NotPlaced    []RouteStop
	ReturnMeters int
}

// TotalMeters is the whole drive, home included.
func (r Route) TotalMeters() int {
	total := r.ReturnMeters
	for _, s := range r.Stops {
		if s.LegMeters != nil {
			total += *s.LegMeters
		}
	}
	return total
}
