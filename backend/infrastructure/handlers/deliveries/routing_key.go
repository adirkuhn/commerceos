package deliveries

import (
	"context"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

type connectionLister interface {
	ListByTenant(ctx context.Context) ([]integrationsDomain.Connection, error)
}

// routingKey is the route planner key connected on the Integrations page:
// the shop's OpenRouteService connection (a disconnected one is never
// listed). Encrypted, as stored.
type routingKey struct{ connections connectionLister }

var _ deliveriesDomain.RoutingKeyRepository = routingKey{}

func (r routingKey) Get(ctx context.Context) (string, error) {
	conns, err := r.connections.ListByTenant(ctx)
	if err != nil {
		return "", err
	}
	for _, c := range conns {
		if c.Provider == integrationsDomain.ProviderOpenRouteService && c.ConsumerSecretEncrypted != "" {
			return c.ConsumerSecretEncrypted, nil
		}
	}
	return "", nil
}
