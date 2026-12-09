package ecb_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/infrastructure/ecb"
)

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	return b
}

func TestParse_daily(t *testing.T) {
	days, err := ecb.Parse(strings.NewReader(string(fixture(t, "daily.xml"))))
	require.NoError(t, err)
	require.Len(t, days, 1)
	require.Equal(t, day("2026-12-04"), days[0].Date)
	require.Equal(t, map[string]int64{"USD": 1_087_600, "JPY": 162_530_000, "GBP": 853_900, "IDR": 17_523_030_000}, days[0].PerEUR)
}

func TestParse_history_is_oldest_first(t *testing.T) {
	days, err := ecb.Parse(strings.NewReader(string(fixture(t, "hist-90d.xml"))))
	require.NoError(t, err)
	require.Len(t, days, 3)
	require.Equal(t, day("2026-12-02"), days[0].Date)
	require.Equal(t, day("2026-12-04"), days[2].Date)
	require.Equal(t, int64(852_120), days[1].PerEUR["GBP"])
}

func TestParse_refuses_what_is_not_the_feed(t *testing.T) {
	for name, body := range map[string]string{
		"not xml":   "<html>maintenance",
		"no days":   `<Envelope><Cube></Cube></Envelope>`,
		"bad date":  `<Envelope><Cube><Cube time="04-12-2026"><Cube currency="USD" rate="1.08"/></Cube></Cube></Envelope>`,
		"bad rate":  `<Envelope><Cube><Cube time="2026-12-04"><Cube currency="USD" rate="-1"/></Cube></Cube></Envelope>`,
		"bad code":  `<Envelope><Cube><Cube time="2026-12-04"><Cube currency="usd" rate="1.08"/></Cube></Cube></Envelope>`,
		"empty day": `<Envelope><Cube><Cube time="2026-12-04"></Cube></Cube></Envelope>`,
	} {
		_, err := ecb.Parse(strings.NewReader(body))
		require.ErrorIs(t, err, ecb.ErrInvalidFeed, name)
	}
}

func TestClient_reads_both_feeds(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/eurofxref-daily.xml":
			_, _ = w.Write(fixture(t, "daily.xml"))
		case "/eurofxref-hist-90d.xml":
			_, _ = w.Write(fixture(t, "hist-90d.xml"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &ecb.Client{BaseURL: srv.URL, HTTP: srv.Client()}
	var _ fx.ECBFeed = c

	latest, err := c.Latest(context.Background())
	require.NoError(t, err)
	require.Equal(t, day("2026-12-04"), latest.Date)

	hist, err := c.Last90Days(context.Background())
	require.NoError(t, err)
	require.Len(t, hist, 3)
	require.Equal(t, []string{"/eurofxref-daily.xml", "/eurofxref-hist-90d.xml"}, paths)
}

func TestClient_an_error_status_is_unavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := &ecb.Client{BaseURL: srv.URL, HTTP: srv.Client()}
	_, err := c.Latest(context.Background())
	require.ErrorIs(t, err, ecb.ErrUnavailable)
}
