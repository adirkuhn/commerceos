package integrations

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// A payment provider delivers its events to CommerceOS's webhook URL and
// signs them with a secret only it makes. Stripe and Revolut both create
// the endpoint through their API and return that secret once, when it is
// made (#413), so the merchant no longer registers it by hand.

var (
	// ErrPaymentWebhookPermission: the key may not manage webhooks (a
	// restricted Stripe key without webhook endpoints write, a Revolut key
	// without the webhooks permission). The merchant can still register
	// the endpoint by hand.
	ErrPaymentWebhookPermission = errs.New("PAYMENT_WEBHOOK_PERMISSION", "the API key may not manage webhooks; give it that permission or register the webhook by hand")
	// ErrPaymentWebhookKeyRejected: the provider refused the key itself.
	ErrPaymentWebhookKeyRejected = errs.New("PAYMENT_WEBHOOK_KEY_REJECTED", "the payment provider refused the API key")
	// ErrPaymentWebhookFailed: the provider could not create the endpoint
	// for another reason (down, an unexpected answer).
	ErrPaymentWebhookFailed = errs.New("PAYMENT_WEBHOOK_FAILED", "the payment provider could not create the webhook; try again or register it by hand")
	// ErrPaymentWebhookUnsupported: the connection's provider has no webhook
	// CommerceOS can register.
	ErrPaymentWebhookUnsupported = errs.New("PAYMENT_WEBHOOK_UNSUPPORTED", "webhooks are registered automatically only for Stripe and Revolut")
)

// PaymentWebhookRegistrar manages one connection's webhook endpoint at the
// provider.
type PaymentWebhookRegistrar interface {
	// Register makes the provider deliver CommerceOS's events to url and
	// returns the signing secret. An endpoint the provider already has for
	// url is replaced: its secret cannot be read back.
	Register(ctx context.Context, url string) (secret string, err error)
	// Unregister removes the provider's endpoints for url; none is no error.
	Unregister(ctx context.Context, url string) error
}

// PaymentWebhookRegistrars builds a registrar for a provider's API key;
// ErrPaymentWebhookUnsupported for a provider without one.
type PaymentWebhookRegistrars interface {
	NewPaymentWebhookRegistrar(provider Provider, apiKey string) (PaymentWebhookRegistrar, error)
}
