package openrouteservice_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

func TestProbe_OneShortDriveWithTheKey(t *testing.T) {
	c, calls := server(t, http.StatusOK, func(string, map[string]any) string { return `{"routes":[{"segments":[{"distance":900}]}]}` })

	require.NoError(t, c.Probe(context.Background(), "my-key"))

	require.Len(t, *calls, 1)
	assert.Equal(t, "/v2/directions/driving-car", (*calls)[0].path)
	assert.Equal(t, "my-key", (*calls)[0].auth)
	assert.Len(t, (*calls)[0].body["coordinates"], 2)
}

func TestProbe_ARefusedKeyIsInvalid(t *testing.T) {
	c, _ := server(t, http.StatusForbidden, func(string, map[string]any) string { return `{"error":"Access disallowed"}` })
	err := c.Probe(context.Background(), "bad")
	assert.ErrorIs(t, err, integrationsDomain.ErrOpenRouteServiceKeyInvalid)
}

func TestProbe_AnUnreachablePlannerIsNotAnInvalidKey(t *testing.T) {
	c, _ := server(t, http.StatusServiceUnavailable, func(string, map[string]any) string { return `down` })
	err := c.Probe(context.Background(), "k")
	assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingUnavailable)
	assert.NotErrorIs(t, err, integrationsDomain.ErrOpenRouteServiceKeyInvalid)
}
