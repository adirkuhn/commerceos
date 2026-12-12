package openrouteservice_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/openrouteservice"
)

func TestProbe_OneShortDriveWithTheKey(t *testing.T) {
	c, calls := server(t, http.StatusOK, func(string, map[string]any) string { return `{"routes":[{"segments":[{"distance":900}]}]}` })

	require.NoError(t, c.Probe(context.Background(), "my-key"))

	require.Len(t, *calls, 1)
	assert.Equal(t, "/openrouteservice/v2/directions/driving-car", (*calls)[0].path)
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

func TestNewClient_UsesHeiGITByDefault(t *testing.T) {
	var host string
	rt := roundTrip(func(r *http.Request) (*http.Response, error) {
		host = r.URL.Scheme + "://" + r.URL.Host
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"routes":[{"segments":[{"distance":1}]}]}`)), Header: http.Header{}}, nil
	})
	c := openrouteservice.NewClient(openrouteservice.Config{HTTPClient: &http.Client{Transport: rt}})

	require.NoError(t, c.Probe(context.Background(), "k"))
	// api.openrouteservice.org answers 410 Gone since 2026-11-24.
	assert.Equal(t, "https://api.heigit.org", host)
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
