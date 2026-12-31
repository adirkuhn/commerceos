package stripe

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/stripe/stripe-go/v82"

	"github.com/adirkuhn/commerceos/domain/integrations"
)

// webhookEvents: the events CommerceOS handles
// (application/payments.StripeEventParser).
var webhookEvents = []string{string(stripe.EventTypeCheckoutSessionCompleted)}

// Webhooks manages a connection's webhook endpoints at Stripe (#413).
type Webhooks struct {
	sc *stripe.Client
}

func NewWebhooks(cfg Config) *Webhooks {
	return &Webhooks{sc: NewClient(cfg).sc}
}

// Register replaces Stripe's endpoints for url with a new one and returns
// its signing secret, which Stripe shows only on creation. The endpoint
// is pinned to the SDK's API version, the shape the event parser reads.
func (w *Webhooks) Register(ctx context.Context, url string) (string, error) {
	if err := w.Unregister(ctx, url); err != nil {
		return "", err
	}
	params := &stripe.WebhookEndpointCreateParams{
		URL:         stripe.String(url),
		APIVersion:  stripe.String(stripe.APIVersion),
		Description: stripe.String("CommerceOS"),
	}
	for _, e := range webhookEvents {
		params.EnabledEvents = append(params.EnabledEvents, stripe.String(e))
	}
	ep, err := w.sc.V1WebhookEndpoints.Create(ctx, params)
	if err != nil {
		return "", webhookErr("create webhook", err)
	}
	if ep.Secret == "" {
		return "", fmt.Errorf("stripe: create webhook: no signing secret: %w", integrations.ErrPaymentWebhookFailed)
	}
	return ep.Secret, nil
}

// Unregister deletes Stripe's endpoints for url.
func (w *Webhooks) Unregister(ctx context.Context, url string) error {
	var ours []string
	for ep, err := range w.sc.V1WebhookEndpoints.List(ctx, &stripe.WebhookEndpointListParams{}) {
		if err != nil {
			return webhookErr("list webhooks", err)
		}
		if ep.URL == url {
			ours = append(ours, ep.ID)
		}
	}
	for _, id := range ours {
		if _, err := w.sc.V1WebhookEndpoints.Delete(ctx, id, nil); err != nil {
			return webhookErr("delete webhook", err)
		}
	}
	return nil
}

// webhookErr types Stripe's refusals; the message never holds the key.
func webhookErr(step string, err error) error {
	var se *stripe.Error
	if errors.As(err, &se) {
		switch se.HTTPStatusCode {
		case http.StatusUnauthorized:
			return fmt.Errorf("stripe: %s: %w", step, integrations.ErrPaymentWebhookKeyRejected)
		case http.StatusForbidden:
			return fmt.Errorf("stripe: %s: %w", step, integrations.ErrPaymentWebhookPermission)
		}
		return fmt.Errorf("stripe: %s: %s %s: %w", step, se.Code, se.Msg, integrations.ErrPaymentWebhookFailed)
	}
	return fmt.Errorf("stripe: %s: %v: %w", step, err, integrations.ErrPaymentWebhookFailed)
}
