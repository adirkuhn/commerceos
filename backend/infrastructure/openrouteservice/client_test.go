package openrouteservice_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/infrastructure/openrouteservice"
)

type call struct {
	path, auth string
	body       map[string]any
}

func server(t *testing.T, status int, reply func(path string, body map[string]any) string) (*openrouteservice.Client, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		calls = append(calls, call{path: r.URL.Path, auth: r.Header.Get("Authorization"), body: body})
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply(r.URL.Path, body)))
	}))
	t.Cleanup(srv.Close)
	return openrouteservice.NewClient(openrouteservice.Config{BaseURL: srv.URL}), &calls
}

var shop = deliveriesDomain.Point{Lon: 4.9, Lat: 52.37}

func TestOrder_SendsOneVehicleFromTheShopAndTheJobsWithTheirTimeRanges(t *testing.T) {
	c, calls := server(t, http.StatusOK, func(string, map[string]any) string {
		return `{"code":0,"routes":[{"vehicle":1,"steps":[{"type":"start"},{"type":"job","id":2},{"type":"job","id":1},{"type":"end"}]}]}`
	})

	order, err := c.Order(context.Background(), "my-key", shop, []deliveriesDomain.RouteJob{
		{Point: deliveriesDomain.Point{Lon: 4.8, Lat: 52.3}, WindowFrom: 32400, WindowTo: 43200, HasWindow: true},
		{Point: deliveriesDomain.Point{Lon: 5.1, Lat: 52.1}},
	})

	require.NoError(t, err)
	assert.Equal(t, []int{1, 0}, order)
	require.Len(t, *calls, 1)
	got := (*calls)[0]
	assert.Equal(t, "/vroom/v0", got.path)
	assert.Equal(t, "my-key", got.auth)
	vehicle := got.body["vehicles"].([]any)[0].(map[string]any)
	assert.Equal(t, "driving-car", vehicle["profile"])
	assert.Equal(t, []any{4.9, 52.37}, vehicle["start"])
	assert.Equal(t, []any{4.9, 52.37}, vehicle["end"])
	jobs := got.body["jobs"].([]any)
	assert.Equal(t, []any{[]any{32400.0, 43200.0}}, jobs[0].(map[string]any)["time_windows"])
	assert.NotContains(t, jobs[1].(map[string]any), "time_windows")
}

func TestLegs_GivesEachLegsMeters(t *testing.T) {
	c, calls := server(t, http.StatusOK, func(string, map[string]any) string {
		return `{"routes":[{"summary":{"distance":3300.4},"segments":[{"distance":1000.4},{"distance":1100.6},{"distance":1200}]}]}`
	})

	legs, err := c.Legs(context.Background(), "k", []deliveriesDomain.Point{shop, {Lon: 1, Lat: 1}, {Lon: 2, Lat: 2}, shop})

	require.NoError(t, err)
	assert.Equal(t, []int{1000, 1101, 1200}, legs)
	assert.Equal(t, "/openrouteservice/v2/directions/driving-car", (*calls)[0].path)
	assert.Len(t, (*calls)[0].body["coordinates"], 4)
}

func TestLegs_ALongDriveIsAskedInParts(t *testing.T) {
	c, calls := server(t, http.StatusOK, func(_ string, body map[string]any) string {
		n := len(body["coordinates"].([]any)) - 1
		segs := make([]map[string]any, n)
		for i := range segs {
			segs[i] = map[string]any{"distance": 10}
		}
		out, _ := json.Marshal(map[string]any{"routes": []any{map[string]any{"segments": segs}}})
		return string(out)
	})
	points := make([]deliveriesDomain.Point, 60)

	legs, err := c.Legs(context.Background(), "k", points)

	require.NoError(t, err)
	assert.Len(t, legs, 59)
	require.Len(t, *calls, 2)
	assert.Len(t, (*calls)[0].body["coordinates"], 50)
	assert.Len(t, (*calls)[1].body["coordinates"], 11, "the second part starts where the first ended")
}

func TestErrors(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		c, _ := server(t, status, func(string, map[string]any) string { return `{"error":"Access to this API has been disallowed"}` })
		_, err := c.Order(context.Background(), "bad", shop, []deliveriesDomain.RouteJob{{}})
		assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingKeyInvalid)
	}

	down, _ := server(t, http.StatusTooManyRequests, func(string, map[string]any) string { return `{"error":"Rate limit exceeded"}` })
	_, err := down.Legs(context.Background(), "k", []deliveriesDomain.Point{shop, shop})
	assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingUnavailable)
	assert.Contains(t, err.Error(), "Rate limit exceeded")

	failed, _ := server(t, http.StatusOK, func(string, map[string]any) string { return `{"code":3,"error":"Infinite loop"}` })
	_, err = failed.Order(context.Background(), "k", shop, []deliveriesDomain.RouteJob{{}})
	assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingUnavailable)

	short, _ := server(t, http.StatusOK, func(string, map[string]any) string { return `{"routes":[{"segments":[]}]}` })
	_, err = short.Legs(context.Background(), "k", []deliveriesDomain.Point{shop, shop})
	assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingUnavailable)

	garbled, _ := server(t, http.StatusOK, func(string, map[string]any) string { return `not json` })
	_, err = garbled.Order(context.Background(), "k", shop, []deliveriesDomain.RouteJob{{}})
	assert.ErrorIs(t, err, deliveriesDomain.ErrRoutingUnavailable)
}
