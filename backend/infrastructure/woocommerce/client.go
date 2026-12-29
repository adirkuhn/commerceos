// Package woocommerce adapts github.com/adirkuhn/go-woocommerce-api to
// domain/integrations' WooClient/WooClientFactory ports, so the domain and
// application layers never import the third-party client directly.
package woocommerce

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	wc "github.com/adirkuhn/go-woocommerce-api"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/netguard"
)

// Factory builds store clients. The store URL is the tenant's own, so every
// request it leads to (REST calls, image downloads, redirects) dials only
// addresses the outbound policy allows.
type Factory struct{ policy *netguard.Policy }

// NewFactory uses the process's outbound policy (netguard.Default).
func NewFactory() *Factory { return NewFactoryWithPolicy(netguard.Default()) }

func NewFactoryWithPolicy(p *netguard.Policy) *Factory { return &Factory{policy: p} }

func (f *Factory) NewClient(storeURL, consumerKey, consumerSecret string) (integrationsDomain.WooClient, error) {
	// go-woocommerce-api builds its base URL as ShopURL + "/wp-json/wc/v3/"
	// with no trailing-slash check of its own -- a store URL saved with a
	// trailing slash (e.g. "https://example.com/") produces a doubled
	// slash ("https://example.com//wp-json/...") on every single request
	// this client makes. Trimming it here, once, is cheaper than fixing
	// the vendored SDK.
	trimmedStoreURL := strings.TrimRight(storeURL, "/")
	httpClient := newStoreHTTPClient(f.policy)
	client, err := wc.New(wc.Config{
		ShopURL:        trimmedStoreURL,
		ConsumerKey:    consumerKey,
		ConsumerSecret: consumerSecret,
		HTTPClient:     httpClient,
	})
	if err != nil {
		return nil, err
	}
	return &wooClient{
		client: client, httpClient: httpClient, imageClient: f.policy.Client(imageRequestTimeout),
		// go-woocommerce-api has no Categories resource and doesn't expose
		// its internal httpClient/baseURL, so ListCategories builds its own
		// request against the same REST base the library itself targets —
		// these three are all it needs to replicate that.
		storeURL: trimmedStoreURL, consumerKey: consumerKey, consumerSecret: consumerSecret,
	}, nil
}

type wooClient struct {
	client *wc.WooCommerce
	// httpClient is shared with the SDK, so our own raw requests get the
	// same 401/403 classification (see authFailureTransport).
	httpClient                            *http.Client
	imageClient                           *http.Client
	storeURL, consumerKey, consumerSecret string
}

// storeRequestTimeout matches go-woocommerce-api's own default.
const storeRequestTimeout = 10 * time.Second

// imageRequestTimeout and maxImageBytes bound one product image download.
const (
	imageRequestTimeout = 60 * time.Second
	maxImageBytes       = 20 << 20
)

func newStoreHTTPClient(p *netguard.Policy) *http.Client {
	return &http.Client{
		Timeout:   storeRequestTimeout,
		Transport: newAuthFailureTransport(p.Transport()),
	}
}

// TestConnection lists a single product as the cheapest real call that
// exercises WooCommerce's REST auth — a non-2xx response (bad key/secret,
// revoked access) surfaces as an error here.
func (c *wooClient) TestConnection(ctx context.Context) error {
	_, _, err := c.client.Products.List(ctx, &wc.ListProductParams{PerPage: 1})
	return err
}

func (c *wooClient) basicAuthHeader() string {
	token := base64.StdEncoding.EncodeToString([]byte(c.consumerKey + ":" + c.consumerSecret))
	return "Basic " + token
}

// DownloadImage is a plain GET — Woo product images are regular media URLs,
// not behind the store's REST API auth.
func (c *wooClient) DownloadImage(ctx context.Context, url string) (io.ReadCloser, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.imageClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		closeBody(resp.Body)
		return nil, "", fmt.Errorf("download image: %s: status %d", url, resp.StatusCode)
	}
	return &cappedBody{body: resp.Body, left: maxImageBytes}, resp.Header.Get("Content-Type"), nil
}

// errImageTooLarge: the image is over maxImageBytes; reading stops there
// rather than storing a cut-off file.
var errImageTooLarge = fmt.Errorf("download image: larger than %d bytes", maxImageBytes)

// cappedBody fails a read past left bytes instead of truncating silently.
type cappedBody struct {
	body io.ReadCloser
	left int64
}

func (b *cappedBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		var one [1]byte
		if n, _ := b.body.Read(one[:]); n > 0 {
			return 0, errImageTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.body.Read(p)
	b.left -= int64(n)
	return n, err
}

func (b *cappedBody) Close() error { return b.body.Close() }
