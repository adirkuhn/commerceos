package paymentwebhooks

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/infrastructure/revolut"
	"github.com/adirkuhn/commerceos/infrastructure/stripe"
)

func TestRegistrars_StripeAndRevolutOnly(t *testing.T) {
	s, err := Registrars{}.NewPaymentWebhookRegistrar(integrations.ProviderStripe, "sk")
	require.NoError(t, err)
	assert.IsType(t, &stripe.Webhooks{}, s)
	r, err := Registrars{}.NewPaymentWebhookRegistrar(integrations.ProviderRevolut, "sk")
	require.NoError(t, err)
	assert.IsType(t, &revolut.Webhooks{}, r)
	_, err = Registrars{}.NewPaymentWebhookRegistrar(integrations.ProviderBol, "k")
	require.ErrorIs(t, err, integrations.ErrPaymentWebhookUnsupported)
}
