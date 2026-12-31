package integrations

import (
	"context"
	"log"

	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// paymentWebhookRegistration registers a new payment connection's webhook
// at the provider (RegisterPaymentWebhookUseCase).
type paymentWebhookRegistration interface {
	Execute(ctx context.Context, connectionID string) error
}

// registerWebhookAfterConnect tries the webhook once the connection is
// saved. A refusal never undoes the connection: the merchant then
// registers the webhook by hand, told why by the code.
func registerWebhookAfterConnect(ctx context.Context, reg paymentWebhookRegistration, connectionID string) (registered bool, code string) {
	if reg == nil {
		return false, ""
	}
	err := reg.Execute(ctx, connectionID)
	if err == nil {
		return true, ""
	}
	if c, _, ok := errs.CodeOf(err); ok {
		return false, c
	}
	log.Printf("payment webhook for connection %s: %v", connectionID, err)
	return false, integrationsDomain.ErrPaymentWebhookFailed.Code()
}
