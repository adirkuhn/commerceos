package myparcel_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/tracking"
	"github.com/adirkuhn/commerceos/infrastructure/myparcel"
)

func serveFile(t *testing.T, path string) myparcel.TrackTraceResult {
	t.Helper()
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	result, err := myparcel.NewClient(myparcel.Config{APIKey: "k", BaseURL: srv.URL}).GetTrackTrace(context.Background(), 123)
	require.NoError(t, err)
	return result
}

func amsterdam(t *testing.T, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Amsterdam")
	require.NoError(t, err)
	at, err := time.ParseInLocation(time.DateTime, s, loc)
	require.NoError(t, err)
	return at
}

// #407: the events are the current one (top level, not repeated in
// history) and the history, newest first, with the numeric status (main
// is often null) and the time read as Amsterdam time, which is what
// MyParcel sends without a zone.
func TestClient_GetTrackTrace_readsTheCarrierEvents(t *testing.T) {
	result := serveFile(t, "testdata/tracktrace_postnl_pickup.json")

	require.Len(t, result.CarrierEvents, 6)
	assert.Equal(t, tracking.Event{Code: "J02", Status: 8, Description: "Zending beschikbaar op PostNL locatie", Place: "Corner shop PpP",
		At: amsterdam(t, "2026-12-30 16:48:55")}, result.CarrierEvents[0])
	assert.Equal(t, tracking.Event{Code: "K70", Status: 5, Description: "We hebben u gemist, zending gaat naar een PostNL locatie", Place: "Depot East",
		At: amsterdam(t, "2026-12-30 15:15:12")}, result.CarrierEvents[1])
	assert.Equal(t, "A01", result.CarrierEvents[5].Code)
	assert.Empty(t, result.CarrierEvents[5].Place)
	assert.True(t, result.CarrierEvents[5].At.Equal(time.Date(2026, 12, 29, 12, 29, 4, 0, time.UTC)), "13:29 Amsterdam is 12:29 UTC")
}

func TestClient_GetTrackTrace_readsTheLocation(t *testing.T) {
	result := serveFile(t, "testdata/tracktrace_postnl_pickup.json")

	require.NotNil(t, result.Location)
	assert.Equal(t, tracking.Address{Name: "Corner shop PpP", Street: "Main street", Number: "12", NumberSuffix: "a", PostalCode: "1234 AB", City: "ENSCHEDE", Country: "NL"}, *result.Location)
}

// DPD: two events at one time are two events; no location anywhere.
func TestClient_GetTrackTrace_dpdEvents(t *testing.T) {
	result := serveFile(t, "testdata/tracktrace_dpd_code5.json")

	require.Len(t, result.CarrierEvents, 6)
	assert.Equal(t, "BetweenDepots", result.CarrierEvents[0].Code)
	assert.Equal(t, "05", result.CarrierEvents[1].Code)
	assert.True(t, result.CarrierEvents[0].At.Equal(result.CarrierEvents[1].At))
	assert.Nil(t, result.Location)
}

// Missing, null, empty or malformed history and location never fail the
// status: a bad event is left out, the rest kept.
func TestClient_GetTrackTrace_oddHistoryNeverFailsTheStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		extra string
		want  int
	}{
		"none":            {``, 0},
		"null":            {`,"history":null`, 0},
		"empty":           {`,"history":[]`, 0},
		"an object":       {`,"history":{"code":"x"}`, 0},
		"a bad time":      {`,"history":[{"code":"A01","status":2,"time":"yesterday"},{"code":"B01","status":3,"time":"2026-12-29 13:33:19"}]`, 1},
		"no time":         {`,"history":[{"code":"A01","status":2}]`, 0},
		"status a string": {`,"history":[{"code":"A01","status":"2","time":"2026-12-29 13:33:19"}]`, 1},
		"a number":        {`,"history":[3]`, 0},
		"location string": {`,"location":"here"`, 0},
		"location array":  {`,"location":[]`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			result, _ := getTrackTrace(t, tc.extra)
			assert.Len(t, result.CarrierEvents, tc.want)
			assert.Equal(t, "distribution", result.StatusMain)
			assert.Nil(t, result.Location)
		})
	}
}

func TestCarrierAdapter_GetTrackTrace_passesEventsAndLocationOn(t *testing.T) {
	body, err := os.ReadFile("testdata/tracktrace_postnl_pickup.json")
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	adapter := myparcel.NewCarrierAdapter(myparcel.NewAdapter(myparcel.NewClient(myparcel.Config{APIKey: "k", BaseURL: srv.URL})))

	result, err := adapter.GetTrackTrace(context.Background(), "123")

	require.NoError(t, err)
	assert.Len(t, result.CarrierEvents, 6)
	require.NotNil(t, result.Location)
	assert.Equal(t, "ENSCHEDE", result.Location.City)
}
