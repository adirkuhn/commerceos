package revolut

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

// The Merchant API's versioned operations (webhooks, payouts, reports)
// live under /api, not /api/1.0, and need the Revolut-Api-Version header.
// The version is the one their published OpenAPI document was checked at.
const (
	defaultMerchantAPI = "https://merchant.revolut.com/api"
	merchantAPIVersion = "2026-10-06"
)

// webhookEvents: the events CommerceOS handles
// (application/payments.RevolutEventParser).
var webhookEvents = []string{"ORDER_COMPLETED"}

// Webhooks manages a connection's webhook endpoints at Revolut (#413).
// Config.BaseURL, when set, is the /api root (tests).
type Webhooks struct {
	key, root string
	http      *http.Client
}

func NewWebhooks(cfg Config) *Webhooks {
	root := cfg.BaseURL
	if root == "" {
		root = defaultMerchantAPI
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Webhooks{key: cfg.APIKey, root: root, http: client}
}

type webhook struct {
	ID            string   `json:"id"`
	URL           string   `json:"url"`
	Events        []string `json:"events"`
	SigningSecret string   `json:"signing_secret"`
}

// Register replaces Revolut's endpoints for url with a new one and returns
// its signing secret.
func (w *Webhooks) Register(ctx context.Context, hookURL string) (string, error) {
	if err := w.Unregister(ctx, hookURL); err != nil {
		return "", err
	}
	var created webhook
	if err := w.do(ctx, http.MethodPost, "/webhooks", webhook{URL: hookURL, Events: webhookEvents}, &created); err != nil {
		return "", fmt.Errorf("revolut: create webhook: %w", err)
	}
	if created.SigningSecret == "" {
		return "", fmt.Errorf("revolut: create webhook: no signing secret: %w", integrations.ErrPaymentWebhookFailed)
	}
	return created.SigningSecret, nil
}

// Unregister deletes Revolut's endpoints for url.
func (w *Webhooks) Unregister(ctx context.Context, hookURL string) error {
	var list struct {
		Webhooks []webhook `json:"webhooks"`
	}
	if err := w.do(ctx, http.MethodGet, "/webhooks", nil, &list); err != nil {
		return fmt.Errorf("revolut: list webhooks: %w", err)
	}
	for _, h := range list.Webhooks {
		if h.URL != hookURL {
			continue
		}
		if err := w.do(ctx, http.MethodDelete, "/webhooks/"+url.PathEscape(h.ID), nil, nil); err != nil {
			return fmt.Errorf("revolut: delete webhook: %w", err)
		}
	}
	return nil
}

// do sends one versioned request; a refusal is typed, and the message
// never holds the key.
func (w *Webhooks) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, w.root+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+w.key)
	req.Header.Set("Revolut-Api-Version", merchantAPIVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := w.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", integrations.ErrPaymentWebhookFailed, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: read: %v", integrations.ErrPaymentWebhookFailed, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return integrations.ErrPaymentWebhookKeyRejected
	case resp.StatusCode == http.StatusForbidden:
		return integrations.ErrPaymentWebhookPermission
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("%w: status %d: %s", integrations.ErrPaymentWebhookFailed, resp.StatusCode, truncate(data, 300))
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: decode: %v", integrations.ErrPaymentWebhookFailed, err)
	}
	return nil
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "…"
	}
	return string(b)
}
