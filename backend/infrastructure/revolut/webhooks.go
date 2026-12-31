package revolut

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

// webhookEvents: the events CommerceOS handles
// (application/payments.RevolutEventParser).
var webhookEvents = []string{"ORDER_COMPLETED"}

// Webhooks manages a connection's webhook endpoints at Revolut (#413).
// Config.BaseURL, when set, is the /api root (tests).
type Webhooks struct {
	api merchantAPI
}

func NewWebhooks(cfg Config) *Webhooks {
	return &Webhooks{api: newMerchantAPI(cfg)}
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

// do sends one request; a refusal is a typed webhook error.
func (w *Webhooks) do(ctx context.Context, method, path string, body, out any) error {
	status, data, err := w.api.call(ctx, method, path, body)
	if err != nil {
		return fmt.Errorf("%w: %v", integrations.ErrPaymentWebhookFailed, err)
	}
	switch {
	case status == http.StatusUnauthorized:
		return integrations.ErrPaymentWebhookKeyRejected
	case status == http.StatusForbidden:
		return integrations.ErrPaymentWebhookPermission
	case status < 200 || status >= 300:
		return fmt.Errorf("%w: status %d: %s", integrations.ErrPaymentWebhookFailed, status, truncate(data, 300))
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: decode: %v", integrations.ErrPaymentWebhookFailed, err)
	}
	return nil
}
