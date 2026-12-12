package deliveries

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

type stubConnections []integrationsDomain.Connection

func (s stubConnections) ListByTenant(context.Context) ([]integrationsDomain.Connection, error) { return s, nil }

func TestRoutingKey_IsTheOpenRouteServiceConnectionsKey(t *testing.T) {
	key, err := routingKey{connections: stubConnections{
		{Provider: integrationsDomain.ProviderMyParcel, ConsumerSecretEncrypted: "myparcel"},
		{Provider: integrationsDomain.ProviderOpenRouteService, ConsumerSecretEncrypted: "ors"},
	}}.Get(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "ors", key)
}

func TestRoutingKey_NoneConnected(t *testing.T) {
	key, err := routingKey{connections: stubConnections{{Provider: integrationsDomain.ProviderMyParcel, ConsumerSecretEncrypted: "x"}}}.Get(context.Background())
	require.NoError(t, err)
	assert.Empty(t, key)
}
