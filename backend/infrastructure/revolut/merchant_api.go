package revolut

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// The Merchant API's versioned operations (webhooks, payouts, report runs)
// live under /api, not /api/1.0, and need the Revolut-Api-Version header.
// The version is the one their published OpenAPI document was checked at.
const (
	defaultMerchantAPI = "https://merchant.revolut.com/api"
	merchantAPIVersion = "2026-10-06"
	// maxResponse caps what one answer is read to (a report file included).
	maxResponse = 32 << 20
)

// merchantAPI sends versioned Merchant API requests with one key.
type merchantAPI struct {
	key, root string
	http      *http.Client
}

// newMerchantAPI: Config.BaseURL, when set, is the /api root (tests).
func newMerchantAPI(cfg Config) merchantAPI {
	root := cfg.BaseURL
	if root == "" {
		root = defaultMerchantAPI
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return merchantAPI{key: cfg.APIKey, root: root, http: client}
}

// call sends one request with body as JSON (none when nil) and returns the
// status and the answer. Callers type the refusals; no error holds the key.
func (m merchantAPI) call(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, m.root+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+m.key)
	req.Header.Set("Revolut-Api-Version", merchantAPIVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := m.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "…"
	}
	return string(b)
}
