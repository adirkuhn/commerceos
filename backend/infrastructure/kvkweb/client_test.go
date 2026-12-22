package kvkweb_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/infrastructure/kvkweb"
)

const configBody = `window.__ENV = {"FOO":"bar","NEXT_PUBLIC_SEARCH_V2_GENERAL_SEARCH_PROFILE_ID":"test-profile-id","NESTED":{"k":1}};`

const results = `{"data":{"startPage":0,"numberOfHits":5,"itemsPerPage":10,"items":[
	{"kvkNummer":"12345678","rechtsvormCode":"BV","vestiging":false,"naam":"Example Shop B.V.","postlocatie":{}},
	{"kvkNummer":"12345678","vestigingsnummer":"000000000002","vestiging":true,"naam":"Example Shop B.V.","inschrijvingstype":"Nevenvestiging",
		"bezoeklocatie":{"straat":"Voorbeeldstraat","huisnummer":"10","postcode":"1012AB","plaats":"Voorbeeldstad"}},
	{"kvkNummer":"12345678","vestigingsnummer":"000000000001","vestiging":true,"naam":"Example Shop B.V.","inschrijvingstype":"Hoofdvestiging",
		"bezoeklocatie":{"straat":"Dorpsplein","huisnummer":"1","huisnummerToevoeging":"A","postcode":"1012ab","plaats":"Voorbeeldstad"}},
	{"kvkNummer":"87654321","vestigingsnummer":"000000000003","vestiging":true,"naam":"Example Bakery","inschrijvingstype":"Hoofdvestiging",
		"bezoeklocatie":{"straat":"Voorbeeldweg","huisnummer":12,"huisnummerToevoeging":"bis","postcode":"9999 ZZ","plaats":"Ergensdorp"}},
	{"kvkNummer":"11223344","vestiging":false,"naam":"Example Foundation"}
],"keyMatches":[]}}`

const empty = `{"data":{"startPage":0,"numberOfHits":0,"itemsPerPage":10,"items":[],"keyMatches":[]}}`

type site struct {
	configCalls atomic.Int32
	searches    atomic.Int32
	config      func(w http.ResponseWriter)
	search      func(w http.ResponseWriter, r *http.Request)
}

func reply(status int, contentType, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

// standIn answers like the KVK website: its configuration and its search.
func standIn(t *testing.T, s *site) *kvkweb.Client {
	t.Helper()
	if s.config == nil {
		s.config = reply(http.StatusOK, "application/javascript", configBody)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.True(t, strings.HasPrefix(r.Header.Get("User-Agent"), "Mozilla/5.0"), "an ordinary browser's user agent")
		assert.Empty(t, r.Header.Get("Cookie"))
		if r.URL.Path == "/config.env.js" {
			s.configCalls.Add(1)
			s.config(w)
			return
		}
		s.searches.Add(1)
		assert.Equal(t, "test-profile-id", r.Header.Get("Profileid"))
		s.search(w, r)
	}))
	t.Cleanup(srv.Close)
	return &kvkweb.Client{SearchURL: srv.URL + "/search", ConfigURL: srv.URL + "/config.env.js", HTTP: srv.Client(), Timeout: 2 * time.Second}
}

func answer(status int, contentType, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { reply(status, contentType, body)(w) }
}

func TestSearch_SendsOnlyTheQuery(t *testing.T) {
	var query map[string][]string
	c := standIn(t, &site{search: func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		reply(http.StatusOK, "application/json", empty)(w)
	}})
	_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example & co"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{
		"q": {"example & co"}, "language": {"nl"}, "site": {"handelsregister"}, "size": {"10"}, "start": {"0"},
		"inschrijvingsstatus": {"ingeschreven"},
	}, query)
}

func TestSearch_MapsResults(t *testing.T) {
	c := standIn(t, &site{search: answer(http.StatusOK, "application/json; charset=utf-8", results)})
	got, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
	require.NoError(t, err)
	assert.Equal(t, []lookups.KVKResult{
		{KVKNumber: "12345678", Name: "Example Shop B.V."},
		{KVKNumber: "12345678", EstablishmentNumber: "000000000002", Name: "Example Shop B.V.", Street: "Voorbeeldstraat", City: "Voorbeeldstad"},
		{KVKNumber: "12345678", EstablishmentNumber: "000000000001", Name: "Example Shop B.V.", Street: "Dorpsplein", City: "Voorbeeldstad", Main: true},
		{KVKNumber: "87654321", EstablishmentNumber: "000000000003", Name: "Example Bakery", Street: "Voorbeeldweg", City: "Ergensdorp", Main: true},
		{KVKNumber: "11223344", Name: "Example Foundation"},
	}, got)
}

func TestSearch_ByNumberSearchesTheNumber(t *testing.T) {
	var asked string
	c := standIn(t, &site{search: func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("q")
		reply(http.StatusOK, "application/json", empty)(w)
	}})
	got, err := c.Search(context.Background(), lookups.KVKQuery{KVKNumber: "12345678"})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, "12345678", asked)
}

func TestProfile_MainEstablishmentOrTheOneAskedFor(t *testing.T) {
	c := standIn(t, &site{search: answer(http.StatusOK, "application/json", results)})

	p, err := c.Profile(context.Background(), "12345678", "")
	require.NoError(t, err)
	assert.Equal(t, &lookups.KVKProfile{KVKNumber: "12345678", EstablishmentNumber: "000000000001", Name: "Example Shop B.V.",
		TradeNames: []string{}, Address: lookups.KVKAddress{Street: "Dorpsplein", HouseNumber: "1", HouseLetter: "A",
			PostalCode: "1012 AB", City: "Voorbeeldstad", Country: "NL"}}, p)
	assert.Equal(t, "1A", p.Address.FullHouseNumber())

	p, err = c.Profile(context.Background(), "12345678", "000000000002")
	require.NoError(t, err)
	assert.Equal(t, "Voorbeeldstraat", p.Address.Street)
	assert.Equal(t, "10", p.Address.FullHouseNumber())

	p, err = c.Profile(context.Background(), "87654321", "")
	require.NoError(t, err)
	assert.Equal(t, "12-bis", p.Address.FullHouseNumber(), "a numeric house number and a long addition")
	assert.Equal(t, "9999 ZZ", p.Address.PostalCode)

	p, err = c.Profile(context.Background(), "11223344", "")
	require.NoError(t, err)
	assert.Equal(t, lookups.KVKAddress{}, p.Address, "a legal entity without an establishment has no address")

	_, err = c.Profile(context.Background(), "99999999", "")
	assert.ErrorIs(t, err, lookups.ErrKVKNotFound)
	_, err = c.Profile(context.Background(), "12345678", "000000000009")
	assert.ErrorIs(t, err, lookups.ErrKVKNotFound)
}

func TestSearch_Failures(t *testing.T) {
	tests := []struct {
		name   string
		answer func(http.ResponseWriter, *http.Request)
		want   error
	}{
		{"server error", answer(http.StatusInternalServerError, "text/plain", "oops"), lookups.ErrKVKUnavailable},
		{"bad gateway", answer(http.StatusBadGateway, "text/html", "<html>bad gateway</html>"), lookups.ErrKVKUnavailable},
		{"challenge behind a 503", answer(http.StatusServiceUnavailable, "text/html", `<html><title>Just a moment...</title><div id="challenge-platform"></div></html>`), lookups.ErrKVKBlocked},
		{"attention required behind a 503", answer(http.StatusServiceUnavailable, "text/html", "<html><title>Attention Required!</title></html>"), lookups.ErrKVKBlocked},
		{"forbidden", answer(http.StatusForbidden, "text/html", "<html>Access denied</html>"), lookups.ErrKVKBlocked},
		{"too many requests", answer(http.StatusTooManyRequests, "application/json", `{}`), lookups.ErrKVKBlocked},
		{"not found", answer(http.StatusNotFound, "application/json", `{}`), lookups.ErrKVKBlocked},
		{"challenge page", answer(http.StatusOK, "text/html", "<!DOCTYPE html><html><title>Just a moment...</title></html>"), lookups.ErrKVKBlocked},
		{"html without content type", answer(http.StatusOK, "", "<html><body>captcha</body></html>"), lookups.ErrKVKBlocked},
		{"malformed json", answer(http.StatusOK, "application/json", `{"data":`), lookups.ErrKVKBlocked},
		{"unexpected json", answer(http.StatusOK, "application/json", `{"message":"moved"}`), lookups.ErrKVKBlocked},
		{"a company named like a challenge is a result", answer(http.StatusOK, "application/json",
			`{"data":{"items":[{"kvkNummer":"12345678","naam":"Captcha B.V.","vestiging":false}]}}`), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := standIn(t, &site{search: tt.answer})
			_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
			if tt.want == nil {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, tt.want)
		})
	}
}

func TestSearch_BodyIsCapped(t *testing.T) {
	huge := `{"data":{"items":[` + strings.Repeat(`{"kvkNummer":"12345678","naam":"Example"},`, 40000) + `{}]}}`
	require.Greater(t, len(huge), 1<<20)
	c := standIn(t, &site{search: answer(http.StatusOK, "application/json", huge)})
	_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
	assert.ErrorIs(t, err, lookups.ErrKVKBlocked, "a cut-off answer is not results")
}

func TestSearch_TimesOut(t *testing.T) {
	release := make(chan struct{})
	c := standIn(t, &site{search: func(http.ResponseWriter, *http.Request) { <-release }})
	t.Cleanup(func() { close(release) })
	c.Timeout = 50 * time.Millisecond
	start := time.Now()
	_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
	assert.ErrorIs(t, err, lookups.ErrKVKUnavailable)
	assert.Less(t, time.Since(start), time.Second)
}

func TestSearch_ServerDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c := &kvkweb.Client{SearchURL: srv.URL + "/search", ConfigURL: srv.URL + "/config.env.js", HTTP: http.DefaultClient}
	_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
	assert.ErrorIs(t, err, lookups.ErrKVKUnavailable)
}

func TestProfileID_IsKeptForHalfAnHour(t *testing.T) {
	s := &site{search: answer(http.StatusOK, "application/json", empty)}
	c := standIn(t, s)
	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	c.Now = func() time.Time { return clock }

	for range 3 {
		_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
		require.NoError(t, err)
	}
	assert.EqualValues(t, 1, s.configCalls.Load())

	clock = clock.Add(31 * time.Minute)
	_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
	require.NoError(t, err)
	assert.EqualValues(t, 2, s.configCalls.Load(), "fetched again after 30 minutes")
}

func TestProfileID_FetchedAgainAfterABadRequest(t *testing.T) {
	s := &site{}
	s.search = func(w http.ResponseWriter, r *http.Request) {
		if s.searches.Load() == 1 {
			reply(http.StatusBadRequest, "application/json", `{"errors":{"profileId":["required"]}}`)(w)
			return
		}
		reply(http.StatusOK, "application/json", empty)(w)
	}
	c := standIn(t, s)
	_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
	assert.ErrorIs(t, err, lookups.ErrKVKBlocked)
	_, err = c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
	require.NoError(t, err)
	assert.EqualValues(t, 2, s.configCalls.Load())
}

func TestProfileID_ConfigurationFailures(t *testing.T) {
	tests := []struct {
		name   string
		config func(http.ResponseWriter)
		want   error
	}{
		{"down", reply(http.StatusInternalServerError, "text/plain", "error"), lookups.ErrKVKUnavailable},
		{"refused", reply(http.StatusForbidden, "text/html", "<html>blocked</html>"), lookups.ErrKVKBlocked},
		{"a page", reply(http.StatusOK, "text/html", "<html>blocked</html>"), lookups.ErrKVKBlocked},
		{"no object", reply(http.StatusOK, "application/javascript", `window.__ENV = "x";`), lookups.ErrKVKBlocked},
		{"empty object", reply(http.StatusOK, "application/javascript", `window.__ENV = {};`), lookups.ErrKVKBlocked},
		{"malformed", reply(http.StatusOK, "application/javascript", `window.__ENV = {invalid json};`), lookups.ErrKVKBlocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &site{config: tt.config, search: answer(http.StatusOK, "application/json", empty)}
			c := standIn(t, s)
			_, err := c.Search(context.Background(), lookups.KVKQuery{Name: "example"})
			assert.ErrorIs(t, err, tt.want)
			assert.EqualValues(t, 0, s.searches.Load(), "no search without a profile id")
		})
	}
}
