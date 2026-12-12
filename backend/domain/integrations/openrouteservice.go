package integrations

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	// ErrOpenRouteServiceKeyRequired: the connect form was sent without a key.
	ErrOpenRouteServiceKeyRequired = errs.New("OPENROUTESERVICE_KEY_REQUIRED", "enter the OpenRouteService API key")
	// ErrOpenRouteServiceKeyInvalid: OpenRouteService refused the key (401/403).
	ErrOpenRouteServiceKeyInvalid = errs.New("OPENROUTESERVICE_KEY_INVALID", "OpenRouteService refused the API key")
	// ErrNotOpenRouteService: the connection tested as a route planner is
	// another provider's.
	ErrNotOpenRouteService = errs.New("OPENROUTESERVICE_WRONG_CONNECTION", "this connection is not an OpenRouteService connection")
)

// RoutePlannerProbe checks a route planner API key with one cheap real
// call: nil when it works, ErrOpenRouteServiceKeyInvalid when refused,
// any other error when the planner can't be reached.
type RoutePlannerProbe interface {
	Probe(ctx context.Context, apiKey string) error
}
