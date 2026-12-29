package netguard_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/internal/netguard"
)

func TestAllowed_blocksEveryAddressThatIsNotPublic(t *testing.T) {
	for _, ip := range []string{
		"127.0.0.1", "127.1.2.3", "::1", // loopback
		"10.0.0.5", "172.18.0.4", "192.168.1.20", "fd00::1", // private (Docker networks, LAN)
		"169.254.169.254", "fe80::1", // link-local (cloud metadata)
		"100.64.0.1",               // carrier-grade NAT
		"0.0.0.0", "::", "0.1.2.3", // unspecified / "this network"
		"224.0.0.1", "ff02::1", // multicast
		"255.255.255.255",                      // broadcast
		"192.0.0.1", "198.18.0.1", "240.0.0.1", // special purpose, benchmarking, reserved
		"::ffff:127.0.0.1", "::ffff:10.0.0.5", // IPv4-mapped
		"64:ff9b::a00:5", // NAT64 of 10.0.0.5
	} {
		assert.False(t, netguard.NewPolicy(nil).Allowed(netip.MustParseAddr(ip)), ip)
	}
}

func TestAllowed_letsPublicAddressesThrough(t *testing.T) {
	for _, ip := range []string{"203.0.113.7", "8.8.8.8", "1.1.1.1", "2a00:1450:4001:80b::200e"} {
		assert.True(t, netguard.NewPolicy(nil).Allowed(netip.MustParseAddr(ip)), ip)
	}
}

// An operator may let a private host through (a self-hosted Ollama on the
// LAN): only the ranges named, nothing else.
func TestAllowed_theOperatorsAllowListOpensOnlyItsRanges(t *testing.T) {
	p := netguard.NewPolicy([]netip.Prefix{netip.MustParsePrefix("192.168.1.20/32")})
	assert.True(t, p.Allowed(netip.MustParseAddr("192.168.1.20")))
	assert.False(t, p.Allowed(netip.MustParseAddr("192.168.1.21")))
	assert.False(t, p.Allowed(netip.MustParseAddr("127.0.0.1")))
}

func TestParsePrefixes(t *testing.T) {
	got, err := netguard.ParsePrefixes(" 192.168.1.20 , 10.8.0.0/16 ")
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("192.168.1.20/32"), netip.MustParsePrefix("10.8.0.0/16")}, got)

	got, err = netguard.ParsePrefixes("")
	require.NoError(t, err)
	assert.Empty(t, got)

	_, err = netguard.ParsePrefixes("not-an-ip")
	assert.Error(t, err)
}

// The check runs on the address actually dialled, after DNS: a hostname
// that resolves to an internal address is refused like the address itself.
func TestClient_refusesAnInternalHostAfterResolvingIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "secret") }))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]

	for _, url := range []string{srv.URL, "http://localhost:" + port} {
		_, err := netguard.NewPolicy(nil).Client(0).Get(url)
		require.Error(t, err, url)
		assert.True(t, errors.Is(err, netguard.ErrBlocked), "%s: %v", url, err)
	}
}

func TestClient_reachesAnAllowedHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer srv.Close()

	resp, err := netguard.NewPolicy([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}).Client(0).Get(srv.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	assert.Equal(t, "ok", string(body))
}

// A public host may redirect to an internal one: every hop is dialled
// through the same check. Here the first hop is allowed and redirects to
// a loopback address that is not.
func TestClient_aRedirectToAnInternalHostIsRefused(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "secret") }))
	defer internal.Close()
	internalURL := strings.Replace(internal.URL, "127.0.0.1", "127.0.0.2", 1)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internalURL, http.StatusFound)
	}))
	defer front.Close()

	p := netguard.NewPolicy([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	_, err := p.Client(0).Get(front.URL)

	assert.True(t, errors.Is(err, netguard.ErrBlocked), "%v", err)
}

func TestClient_followsAtMostFiveRedirects(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/again", http.StatusFound)
	}))
	defer srv.Close()

	_, err := netguard.NewPolicy([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}).Client(0).Get(srv.URL)

	assert.ErrorContains(t, err, "redirects")
}

// A proxy from the environment would be dialled instead of the target,
// so the check would see only the proxy: the guarded transport uses none.
func TestTransport_usesNoProxy(t *testing.T) {
	tr := netguard.NewPolicy(nil).Transport()
	assert.Nil(t, tr.Proxy)
}

func TestDialer_refusesAnInternalAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()

	_, err = netguard.NewPolicy(nil).Dialer(0).DialContext(context.Background(), "tcp", ln.Addr().String())

	assert.True(t, errors.Is(err, netguard.ErrBlocked), "%v", err)
}

func TestCheckHost_resolvesAndChecksEveryAddress(t *testing.T) {
	p := netguard.NewPolicy(nil)
	assert.ErrorIs(t, p.CheckHost(context.Background(), "localhost"), netguard.ErrBlocked)
	assert.ErrorIs(t, p.CheckHost(context.Background(), "10.0.0.5"), netguard.ErrBlocked)
	assert.NoError(t, p.CheckHost(context.Background(), "203.0.113.7"))
}

// Default is the process's policy: OUTBOUND_ALLOW_PRIVATE, read once.
func TestFromEnv(t *testing.T) {
	t.Setenv("OUTBOUND_ALLOW_PRIVATE", "192.168.1.20")
	p, err := netguard.FromEnv()
	require.NoError(t, err)
	assert.True(t, p.Allowed(netip.MustParseAddr("192.168.1.20")))
	assert.False(t, p.Allowed(netip.MustParseAddr("10.0.0.5")))
}

func TestNilPolicy_allowsPublicAddressesOnly(t *testing.T) {
	var p *netguard.Policy
	assert.False(t, p.Allowed(netip.MustParseAddr("127.0.0.1")))
	assert.True(t, p.Allowed(netip.MustParseAddr("203.0.113.7")))
}
