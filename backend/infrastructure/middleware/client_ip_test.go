package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

func clientIPOf(t *testing.T, trusted []string, remoteAddr string, headers map[string]string) string {
	t.Helper()
	r := gin.New()
	require.NoError(t, middleware.UseTrustedProxies(r, trusted))
	var got string
	r.GET("/ip", func(c *gin.Context) { got = c.ClientIP() })
	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = remoteAddr
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	r.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

var dockerRanges = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}

// Every per-IP limit (scanner pairing code, public quote, email change,
// phone sign-in) keys on ClientIP: a header from the client itself must
// never choose it.
func TestUseTrustedProxies_aClientCannotChooseItsIPWithAHeader(t *testing.T) {
	got := clientIPOf(t, dockerRanges, "203.0.113.7:5000", map[string]string{
		"X-Forwarded-For": "198.51.100.1", "X-Real-IP": "198.51.100.2",
	})
	assert.Equal(t, "203.0.113.7", got)
}

func TestUseTrustedProxies_behindTheProxyTheForwardedClientCounts(t *testing.T) {
	got := clientIPOf(t, dockerRanges, "172.18.0.5:5000", map[string]string{"X-Forwarded-For": "203.0.113.7"})
	assert.Equal(t, "203.0.113.7", got)
}

// The proxy appends the peer it saw: an address the client put in front
// is skipped, the right-most untrusted one is the client.
func TestUseTrustedProxies_aSpoofedHopInFrontOfTheRealClientIsIgnored(t *testing.T) {
	got := clientIPOf(t, dockerRanges, "172.18.0.5:5000", map[string]string{"X-Forwarded-For": "198.51.100.1, 203.0.113.7"})
	assert.Equal(t, "203.0.113.7", got)
}

// X-Real-IP is not read: Traefik sets X-Forwarded-For, and one header
// keeps one rule.
func TestUseTrustedProxies_xRealIPIsNotRead(t *testing.T) {
	got := clientIPOf(t, dockerRanges, "172.18.0.5:5000", map[string]string{"X-Real-IP": "198.51.100.2"})
	assert.Equal(t, "172.18.0.5", got)
}

func TestUseTrustedProxies_noProxiesTrustsNoHeader(t *testing.T) {
	got := clientIPOf(t, nil, "172.18.0.5:5000", map[string]string{"X-Forwarded-For": "203.0.113.7"})
	assert.Equal(t, "172.18.0.5", got)
}

func TestUseTrustedProxies_refusesAnInvalidRange(t *testing.T) {
	assert.Error(t, middleware.UseTrustedProxies(gin.New(), []string{"not-an-ip"}))
}
