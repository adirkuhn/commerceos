package myparcel_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/deliverywindow"
	"github.com/adirkuhn/commerceos/infrastructure/myparcel"
)

const momentStart = `{"date":"2019-02-19 17:15:00.000000","timezone_type":3,"timezone":"Europe/Amsterdam"}`
const momentEnd = `{"date":"2019-02-19 19:45:00.000000","timezone_type":3,"timezone":"Europe/Amsterdam"}`

// trackTraceServer answers GET /tracktraces/{id} with one tracktrace whose
// extra fields are extra, and records each request's query.
func trackTraceServer(t *testing.T, extra string, queries *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*queries = append(*queries, r.URL.RawQuery)
		assert.Equal(t, "/tracktraces/123", r.URL.Path)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":{"tracktraces":[{"status":{"current":5,"main":"distribution"}` + extra + `}]}}`))
	}))
}

func getTrackTrace(t *testing.T, extra string) (myparcel.TrackTraceResult, []string) {
	t.Helper()
	var queries []string
	srv := trackTraceServer(t, extra, &queries)
	defer srv.Close()
	c := myparcel.NewClient(myparcel.Config{APIKey: "k", BaseURL: srv.URL})
	result, err := c.GetTrackTrace(context.Background(), 123)
	require.NoError(t, err)
	assert.Equal(t, 5, result.StatusCode)
	return result, queries
}

func TestClient_GetTrackTrace_asksForAndParsesTheDeliveryMoment(t *testing.T) {
	result, queries := getTrackTrace(t, `,"delivery_moment_type":"expected","delivery_moment":{"start":`+momentStart+`,"end":`+momentEnd+`}`)

	assert.Equal(t, []string{"extra_info=delivery_moment"}, queries)
	require.NotNil(t, result.DeliveryWindow)
	w := *result.DeliveryWindow
	assert.Equal(t, deliverywindow.KindExpected, w.Kind)
	assert.Equal(t, "Europe/Amsterdam", w.TimeZone)
	assert.True(t, w.Start.Equal(time.Date(2019, 2, 19, 16, 15, 0, 0, time.UTC)), "17:15 Amsterdam winter time: %s", w.Start)
	assert.True(t, w.End.Equal(time.Date(2019, 2, 19, 18, 45, 0, 0, time.UTC)), w.End)
}

func TestClient_GetTrackTrace_summerTime(t *testing.T) {
	result, _ := getTrackTrace(t, `,"delivery_moment_type":"estimated","delivery_moment":{"start":{"date":"2026-07-15 09:00:00.000000","timezone_type":3,"timezone":"Europe/Amsterdam"},"end":{"date":"2026-07-15 11:00:00","timezone_type":3,"timezone":"Europe/Amsterdam"}}`)
	require.NotNil(t, result.DeliveryWindow)
	assert.Equal(t, deliverywindow.KindEstimated, result.DeliveryWindow.Kind)
	assert.True(t, result.DeliveryWindow.Start.Equal(time.Date(2026, 7, 15, 7, 0, 0, 0, time.UTC)), result.DeliveryWindow.Start)
	assert.True(t, result.DeliveryWindow.End.Equal(time.Date(2026, 7, 15, 9, 0, 0, 0, time.UTC)), "without microseconds too")
}

// No window, only a start, a malformed date or an odd shape: no window,
// and never an error -- the status still comes through.
func TestClient_GetTrackTrace_missingOrMalformedMomentIsNoWindow(t *testing.T) {
	for name, extra := range map[string]string{
		"none":           ``,
		"null":           `,"delivery_moment":null`,
		"empty list":     `,"delivery_moment_type":null,"delivery_moment":[]`,
		"only a start":   `,"delivery_moment_type":"expected","delivery_moment":{"start":` + momentStart + `}`,
		"malformed date": `,"delivery_moment_type":"expected","delivery_moment":{"start":{"date":"19-02-2019 17u15","timezone":"Europe/Amsterdam"},"end":` + momentEnd + `}`,
		"unknown zone":   `,"delivery_moment_type":"expected","delivery_moment":{"start":{"date":"2019-02-19 17:15:00.000000","timezone":"Nowhere/Land"},"end":` + momentEnd + `}`,
		"a string":       `,"delivery_moment":"soon"`,
	} {
		t.Run(name, func(t *testing.T) {
			result, _ := getTrackTrace(t, extra)
			assert.Nil(t, result.DeliveryWindow)
			assert.Equal(t, "distribution", result.StatusMain)
		})
	}
}

// The call asking for the moment fails: the status is fetched again
// without it, so the message still goes, without a time.
func TestClient_GetTrackTrace_failedMomentCallFallsBackToThePlainStatus(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Query().Get("extra_info") != "" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"errors":[{"message":"extra_info not supported"}]}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":{"tracktraces":[{"status":{"current":5,"main":"distribution"}}]}}`))
	}))
	defer srv.Close()

	c := myparcel.NewClient(myparcel.Config{APIKey: "k", BaseURL: srv.URL})
	result, err := c.GetTrackTrace(context.Background(), 123)

	require.NoError(t, err)
	assert.Equal(t, []string{"extra_info=delivery_moment", ""}, queries)
	assert.Equal(t, 5, result.StatusCode)
	assert.Nil(t, result.DeliveryWindow)
}

func TestCarrierAdapter_GetTrackTrace_passesTheWindowOn(t *testing.T) {
	var queries []string
	srv := trackTraceServer(t, `,"delivery_moment_type":"expected","delivery_moment":{"start":`+momentStart+`,"end":`+momentEnd+`}`, &queries)
	defer srv.Close()
	adapter := myparcel.NewCarrierAdapter(myparcel.NewAdapter(myparcel.NewClient(myparcel.Config{APIKey: "k", BaseURL: srv.URL})))

	result, err := adapter.GetTrackTrace(context.Background(), "123")

	require.NoError(t, err)
	require.NotNil(t, result.DeliveryWindow)
	assert.Equal(t, deliverywindow.KindExpected, result.DeliveryWindow.Kind)
}
