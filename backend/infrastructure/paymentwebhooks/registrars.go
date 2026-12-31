// Package paymentwebhooks picks the provider's webhook registrar for a
// payment connection (#413).
package paymentwebhooks

import (
	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/revolut"
	"github.com/adirkuhn/commerceos/infrastructure/stripe"
)

// builders: the providers whose webhooks CommerceOS registers.
var builders = map[integrations.Provider]func(apiKey string) integrations.PaymentWebhookRegistrar{
	integrations.ProviderStripe: func(k string) integrations.PaymentWebhookRegistrar {
		return stripe.NewWebhooks(stripe.Config{APIKey: k})
	},
	integrations.ProviderRevolut: func(k string) integrations.PaymentWebhookRegistrar {
		return revolut.NewWebhooks(revolut.Config{APIKey: k})
	},
}

// Registrars implements integrations.PaymentWebhookRegistrars.
type Registrars struct{}

func (Registrars) NewPaymentWebhookRegistrar(p integrations.Provider, apiKey string) (integrations.PaymentWebhookRegistrar, error) {
	build, ok := builders[p]
	if !ok {
		return nil, integrations.ErrPaymentWebhookUnsupported
	}
	return build(apiKey), nil
}
