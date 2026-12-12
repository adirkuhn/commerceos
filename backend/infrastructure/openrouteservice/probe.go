package openrouteservice

import (
	"context"
	"errors"
	"fmt"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// probeLeg is the drive asked for to check a key: one short directions
// request (two points ~1 km apart in the Netherlands, where routes are
// planned), the cheapest call that needs a valid key.
var probeLeg = []deliveriesDomain.Point{{Lon: 4.8952, Lat: 52.3702}, {Lon: 4.9041, Lat: 52.3676}}

// Probe checks an API key with one real call: a refused key is
// integrations' ErrOpenRouteServiceKeyInvalid, anything else stays
// deliveries' ErrRoutingUnavailable.
func (c *Client) Probe(ctx context.Context, apiKey string) error {
	_, err := c.Legs(ctx, apiKey, probeLeg)
	if errors.Is(err, deliveriesDomain.ErrRoutingKeyInvalid) {
		return fmt.Errorf("%w: %w", integrationsDomain.ErrOpenRouteServiceKeyInvalid, err)
	}
	return err
}

var _ integrationsDomain.RoutePlannerProbe = (*Client)(nil)
