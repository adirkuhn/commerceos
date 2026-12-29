package evolutionapi_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/evolutionapi"
)

// fakeGateway answers like Evolution GO: /instance/status with the
// instance's key, /instance/all with the global key.
func fakeGateway(t *testing.T, status string, all string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/instance/status" && r.Header.Get("apikey") == "instance-key":
			_, _ = io.WriteString(w, status)
		case r.URL.Path == "/instance/all" && r.Header.Get("apikey") == "admin-key":
			_, _ = io.WriteString(w, all)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"not authorized"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

const allInstances = `{"message":"success","data":[
 {"id":"1","name":"other","token":"t-1","jid":"31600000001:1@s.whatsapp.net","connected":true,"disconnect_reason":""},
 {"id":"2","name":"shop","token":"t-2","jid":"31612345678:12@s.whatsapp.net","connected":false,"disconnect_reason":"401: logged out from another device","qrcode":""}]}`

func reader(t *testing.T, baseURL, apiKey, adminKey string) integrations.EvolutionInstanceReader {
	t.Helper()
	r, err := evolutionapi.NewClientFactory().NewInstanceReader(baseURL, "shop", apiKey, adminKey)
	require.NoError(t, err)
	return r
}

func TestStatus_readsConnectedAndLoggedIn(t *testing.T) {
	srv := fakeGateway(t, `{"message":"success","data":{"Connected":true,"LoggedIn":false,"Name":""}}`, "")

	got, err := reader(t, srv.URL, "instance-key", "").Status(context.Background())

	require.NoError(t, err)
	assert.Equal(t, integrations.EvolutionStatus{Connected: true, LoggedIn: false}, got)
}

func TestStatus_aRefusedKeyIsUnauthorized(t *testing.T) {
	srv := fakeGateway(t, "", "")

	_, err := reader(t, srv.URL, "wrong", "").Status(context.Background())

	assert.ErrorIs(t, err, integrations.ErrEvolutionUnauthorized)
}

func TestStatus_aGatewayErrorIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer srv.Close()

	_, err := reader(t, srv.URL, "instance-key", "").Status(context.Background())

	require.Error(t, err)
	assert.NotErrorIs(t, err, integrations.ErrEvolutionUnauthorized)
}

// The admin list carries every instance's token: only this instance's
// number, state and reason come out of it.
func TestInstance_findsThisInstanceByName(t *testing.T) {
	srv := fakeGateway(t, "", allInstances)

	got, err := reader(t, srv.URL, "instance-key", "admin-key").Instance(context.Background())

	require.NoError(t, err)
	assert.Equal(t, &integrations.EvolutionInstance{Name: "shop", Jid: "31612345678:12@s.whatsapp.net", LoggedIn: false,
		DisconnectReason: "401: logged out from another device"}, got)
}

func TestInstance_withoutAnAdminKeyReadsNothing(t *testing.T) {
	got, err := reader(t, "http://127.0.0.1:1", "instance-key", "").Instance(context.Background())

	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestInstance_aRefusedAdminKeyIsUnauthorized(t *testing.T) {
	srv := fakeGateway(t, "", allInstances)

	_, err := reader(t, srv.URL, "instance-key", "wrong").Instance(context.Background())

	assert.ErrorIs(t, err, integrations.ErrEvolutionUnauthorized)
}

func TestInstance_anInstanceNotOnTheGatewayIsNil(t *testing.T) {
	srv := fakeGateway(t, "", `{"message":"success","data":[{"name":"other","jid":"31600000001@s.whatsapp.net"}]}`)

	got, err := reader(t, srv.URL, "instance-key", "admin-key").Instance(context.Background())

	require.NoError(t, err)
	assert.Nil(t, got)
}

// A gateway that does not answer must not hold the page: the reads give
// up after a few seconds.
func TestStatus_aSilentGatewayGivesUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()

	start := time.Now()
	_, err := reader(t, srv.URL, "instance-key", "").Status(context.Background())

	require.Error(t, err)
	assert.Less(t, time.Since(start), 7*time.Second)
}
