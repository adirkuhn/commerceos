package pdok_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/infrastructure/pdok"
)

func pointServer(t *testing.T, body string, status int, gotQuery *string) *pdok.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotQuery != nil {
			*gotQuery = r.URL.RawQuery
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return pdok.NewClient(pdok.Config{BaseURL: srv.URL})
}

const damrak = `{"response":{"docs":[{"postcode":"1012LG","huisnummer":1,"centroide_ll":"POINT(4.89803846 52.37714446)"}]}}`

func TestClient_Locate_givesTheBuildingsPoint(t *testing.T) {
	var q string
	c := pointServer(t, damrak, http.StatusOK, &q)

	p, err := c.Locate(context.Background(), deliveriesDomain.Place{Country: "NL", Postcode: "1012 lg", Address1: "Damrak 1A"})

	require.NoError(t, err)
	assert.InDelta(t, 4.89803846, p.Lon, 1e-9)
	assert.InDelta(t, 52.37714446, p.Lat, 1e-9)
	assert.Contains(t, q, "q=1012LG+1")
	assert.Contains(t, q, "fq=type%3Aadres")
	assert.Contains(t, q, "centroide_ll")
}

func TestClient_Locate_aBlankCountryIsTheNetherlands(t *testing.T) {
	c := pointServer(t, damrak, http.StatusOK, nil)
	_, err := c.Locate(context.Background(), deliveriesDomain.Place{Postcode: "1012LG", Address1: "Damrak 1"})
	assert.NoError(t, err)
}

func TestClient_Locate_notFound(t *testing.T) {
	for name, tc := range map[string]struct {
		place deliveriesDomain.Place
		body  string
	}{
		"outside the Netherlands": {deliveriesDomain.Place{Country: "BE", Postcode: "1000", Address1: "Rue 1"}, damrak},
		"no house number":         {deliveriesDomain.Place{Country: "NL", Postcode: "1012LG", Address1: "Damrak"}, damrak},
		"another postcode found":  {deliveriesDomain.Place{Country: "NL", Postcode: "9999ZZ", Address1: "Weg 1"}, damrak},
		"another number found":    {deliveriesDomain.Place{Country: "NL", Postcode: "1012LG", Address1: "Damrak 3"}, damrak},
		"nothing found":           {deliveriesDomain.Place{Country: "NL", Postcode: "1012LG", Address1: "Damrak 1"}, `{"response":{"docs":[]}}`},
		"no point":                {deliveriesDomain.Place{Country: "NL", Postcode: "1012LG", Address1: "Damrak 1"}, `{"response":{"docs":[{"postcode":"1012LG","huisnummer":1,"centroide_ll":""}]}}`},
	} {
		t.Run(name, func(t *testing.T) {
			c := pointServer(t, tc.body, http.StatusOK, nil)
			_, err := c.Locate(context.Background(), tc.place)
			assert.ErrorIs(t, err, deliveriesDomain.ErrPlaceNotFound)
		})
	}
}

func TestClient_Locate_aFailingRegisterIsAnError(t *testing.T) {
	c := pointServer(t, `oops`, http.StatusBadGateway, nil)
	_, err := c.Locate(context.Background(), deliveriesDomain.Place{Country: "NL", Postcode: "1012LG", Address1: "Damrak 1"})
	require.Error(t, err)
	assert.NotErrorIs(t, err, deliveriesDomain.ErrPlaceNotFound)
}
