package woocommerce

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/internal/netguard"
)

var loopbackAllowed = netguard.NewPolicy([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")})

// The store URL is the tenant's own: one pointing at an internal address
// (here loopback, standing for a Docker service or the metadata address)
// reaches nothing.
func TestFactory_aStoreOnAnInternalAddressIsRefused(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "[]") }))
	defer server.Close()

	client, err := NewFactoryWithPolicy(netguard.NewPolicy(nil)).NewClient(server.URL, "ck", "cs")
	require.NoError(t, err)

	err = client.TestConnection(context.Background())
	assert.True(t, errors.Is(err, netguard.ErrBlocked), "%v", err)
}

// A store's product data names the image URLs: one on an internal address
// is not fetched (and could otherwise be stored as public product media).
func TestDownloadImage_anInternalImageURLIsRefused(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = io.WriteString(w, "png")
	}))
	defer internal.Close()

	client, err := NewFactoryWithPolicy(netguard.NewPolicy(nil)).NewClient("https://store.example", "ck", "cs")
	require.NoError(t, err)

	_, _, err = client.DownloadImage(context.Background(), internal.URL+"/secret.png")
	assert.True(t, errors.Is(err, netguard.ErrBlocked), "%v", err)
}

func TestDownloadImage_stopsPastTheSizeLimit(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = io.Copy(w, io.LimitReader(zeros{}, maxImageBytes+10))
	}))
	defer big.Close()
	client, err := NewFactoryWithPolicy(loopbackAllowed).NewClient("https://store.example", "ck", "cs")
	require.NoError(t, err)

	body, _, err := client.DownloadImage(context.Background(), big.URL)
	require.NoError(t, err)
	defer body.Close()
	_, err = io.ReadAll(body)

	assert.ErrorIs(t, err, errImageTooLarge)
}

func TestDownloadImage_anImageAtTheLimitIsReadWhole(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.Copy(w, strings.NewReader(strings.Repeat("x", 1000)))
	}))
	defer srv.Close()
	client, err := NewFactoryWithPolicy(loopbackAllowed).NewClient("https://store.example", "ck", "cs")
	require.NoError(t, err)

	body, _, err := client.DownloadImage(context.Background(), srv.URL)
	require.NoError(t, err)
	defer body.Close()
	data, err := io.ReadAll(body)

	require.NoError(t, err)
	assert.Len(t, data, 1000)
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}
