package kvk_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/infrastructure/kvk"
)

const testKey = "l7xxexample0000000000000000000000000"

type call struct{ path, query, key string }

// standIn answers each path with its (status, body); unknown paths 404.
func standIn(t *testing.T, routes map[string][2]any, calls *[]call) *kvk.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls != nil {
			*calls = append(*calls, call{r.URL.Path, r.URL.RawQuery, r.Header.Get("apikey")})
		}
		route, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"fout":[{"code":"IPD0004","omschrijving":"niet gevonden"}]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(route[0].(int))
		_, _ = w.Write([]byte(route[1].(string)))
	}))
	t.Cleanup(srv.Close)
	return &kvk.Client{ProductionURL: srv.URL + "/api", TestURL: srv.URL + "/test/api", HTTP: srv.Client()}
}

var prod = lookups.KVKAccess{Key: testKey, Environment: lookups.KVKProduction}

const searchBody = `{"pagina":1,"resultatenPerPagina":10,"totaal":2,"resultaten":[
 {"kvkNummer":"12345678","vestigingsnummer":"000012345678","naam":"Example Shop B.V.","adres":{"binnenlandsAdres":{"type":"bezoekadres","straatnaam":"Voorbeeldstraat","plaats":"Amsterdam"}},"type":"hoofdvestiging"},
 {"kvkNummer":"12345678","naam":"Example Shop B.V.","type":"rechtspersoon"}]}`

func TestSearch_ByName(t *testing.T) {
	var calls []call
	c := standIn(t, map[string][2]any{"/api/v2/zoeken": {http.StatusOK, searchBody}}, &calls)

	res, err := c.Search(context.Background(), prod, lookups.KVKQuery{Name: "Example Shop"})
	require.NoError(t, err)
	require.Len(t, calls, 1)
	assert.Equal(t, testKey, calls[0].key)
	assert.Equal(t, "naam=Example+Shop&pagina=1&resultatenPerPagina=20", calls[0].query)
	require.Len(t, res, 2)
	assert.Equal(t, lookups.KVKResult{KVKNumber: "12345678", EstablishmentNumber: "000012345678", Name: "Example Shop B.V.",
		Street: "Voorbeeldstraat", City: "Amsterdam", Main: true}, res[0])
	assert.Equal(t, lookups.KVKResult{KVKNumber: "12345678", Name: "Example Shop B.V."}, res[1])
}

func TestSearch_ByNumber_OnTheTestAPI(t *testing.T) {
	var calls []call
	c := standIn(t, map[string][2]any{"/test/api/v2/zoeken": {http.StatusOK, searchBody}}, &calls)
	_, err := c.Search(context.Background(), lookups.KVKAccess{Key: testKey, Environment: lookups.KVKTest}, lookups.KVKQuery{KVKNumber: "12345678"})
	require.NoError(t, err)
	assert.Equal(t, "kvkNummer=12345678&pagina=1&resultatenPerPagina=20", calls[0].query)
}

func TestSearch_NothingFound_IsEmpty(t *testing.T) {
	c := standIn(t, nil, nil)
	res, err := c.Search(context.Background(), prod, lookups.KVKQuery{Name: "Nobody"})
	require.NoError(t, err)
	assert.Empty(t, res)
}

func TestErrors(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusUnauthorized:        lookups.ErrKVKKeyRejected,
		http.StatusForbidden:           lookups.ErrKVKKeyRejected,
		http.StatusTooManyRequests:     lookups.ErrKVKRateLimited,
		http.StatusInternalServerError: lookups.ErrKVKUnavailable,
		http.StatusBadGateway:          lookups.ErrKVKUnavailable,
	} {
		c := standIn(t, map[string][2]any{
			"/api/v2/zoeken":                  {status, `{}`},
			"/api/v1/basisprofielen/12345678": {status, `{}`},
		}, nil)
		_, err := c.Search(context.Background(), prod, lookups.KVKQuery{Name: "Example"})
		assert.ErrorIs(t, err, want, "search %d", status)
		_, err = c.Profile(context.Background(), prod, "12345678", "")
		assert.ErrorIs(t, err, want, "profile %d", status)
	}

	c := &kvk.Client{ProductionURL: "http://127.0.0.1:1/api", HTTP: http.DefaultClient}
	_, err := c.Search(context.Background(), prod, lookups.KVKQuery{Name: "Example"})
	assert.ErrorIs(t, err, lookups.ErrKVKUnavailable)
}

const profileBody = `{"kvkNummer":"12345678","naam":"Example Shop B.V.",
 "handelsnamen":[{"naam":"Example Shop B.V.","volgorde":0},{"naam":"Example Webshop","volgorde":1}],
 "_embedded":{
  "hoofdvestiging":{"vestigingsnummer":"000012345678","adressen":[
    {"type":"correspondentieadres","straatnaam":"Postbus","postbusnummer":1,"postcode":"1000AA","plaats":"Amsterdam","land":"Nederland"},
    {"type":"bezoekadres","straatnaam":"Voorbeeldstraat","huisnummer":1,"huisletter":"a","huisnummerToevoeging":"2","postcode":"1234AB","plaats":"Amsterdam","land":"Nederland"}]},
  "eigenaar":{"rechtsvorm":"BeslotenVennootschap","uitgebreideRechtsvorm":"Besloten Vennootschap"}}}`

func TestProfile_MainEstablishment(t *testing.T) {
	var calls []call
	c := standIn(t, map[string][2]any{"/api/v1/basisprofielen/12345678": {http.StatusOK, profileBody}}, &calls)

	p, err := c.Profile(context.Background(), prod, "12345678", "")
	require.NoError(t, err)
	assert.Equal(t, "geoData=false", calls[0].query)
	assert.Equal(t, &lookups.KVKProfile{
		KVKNumber: "12345678", EstablishmentNumber: "000012345678", Name: "Example Shop B.V.",
		TradeNames: []string{"Example Shop B.V.", "Example Webshop"}, LegalForm: "B.V.",
		Address: lookups.KVKAddress{Street: "Voorbeeldstraat", HouseNumber: "1", HouseLetter: "a", Addition: "2",
			PostalCode: "1234 AB", City: "Amsterdam", Country: "NL"},
	}, p)
}

func TestProfile_OtherEstablishment(t *testing.T) {
	var calls []call
	c := standIn(t, map[string][2]any{
		"/api/v1/basisprofielen/12345678": {http.StatusOK, profileBody},
		"/api/v1/vestigingsprofielen/000087654321": {http.StatusOK, `{"vestigingsnummer":"000087654321","kvkNummer":"12345678",
			"adressen":[{"type":"bezoekadres","straatnaam":"Teststraat","huisnummer":9,"postcode":"5678CD","plaats":"Utrecht","land":"Nederland"}]}`},
	}, &calls)

	p, err := c.Profile(context.Background(), prod, "12345678", "000087654321")
	require.NoError(t, err)
	assert.Len(t, calls, 2)
	assert.Equal(t, "000087654321", p.EstablishmentNumber)
	assert.Equal(t, lookups.KVKAddress{Street: "Teststraat", HouseNumber: "9", PostalCode: "5678 CD", City: "Utrecht", Country: "NL"}, p.Address)
	assert.Equal(t, "Example Shop B.V.", p.Name)
}

func TestProfile_NotFound(t *testing.T) {
	c := standIn(t, nil, nil)
	_, err := c.Profile(context.Background(), prod, "12345678", "")
	assert.ErrorIs(t, err, lookups.ErrKVKNotFound)
}

func TestProfile_ForeignAndUnknownLegalForm(t *testing.T) {
	c := standIn(t, map[string][2]any{"/api/v1/basisprofielen/12345678": {http.StatusOK, `{"kvkNummer":"12345678","naam":"Beispiel GmbH",
		"_embedded":{"hoofdvestiging":{"vestigingsnummer":"000012345678","adressen":[{"type":"bezoekadres","volledigAdres":"Beispielweg 1 Berlin","straatnaam":"Beispielweg","huisnummer":1,"plaats":"Berlin","land":"Duitsland"}]},
		"eigenaar":{"rechtsvorm":"BuitenlandseRechtsvorm","uitgebreideRechtsvorm":"Buitenlandse rechtsvorm"}}}`}}, nil)
	p, err := c.Profile(context.Background(), prod, "12345678", "")
	require.NoError(t, err)
	assert.Equal(t, "Buitenlandse rechtsvorm", p.LegalForm)
	assert.Equal(t, "", p.Address.Country, "a foreign country name is not guessed")
	assert.Equal(t, "Berlin", p.Address.City)
}
