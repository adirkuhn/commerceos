package whatsapp

import (
	"context"
	"errors"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// sentMessageKeeper saves a message in the shop's sent-message history
// before it goes (application/messagecenter.RecordSentEmailUseCase.Keep):
// one it cannot save is not sent, and one saved before under the same
// key is not sent again (mcDomain.ErrSentEmailDuplicate).
type sentMessageKeeper interface {
	Keep(ctx context.Context, e mcDomain.SentEmail, send func(context.Context) error) error
}

// sendKept sends text to phone, saved in history first as e (its source,
// links and key); nil history saves nothing. A message saved before
// under e's key was handled then: nil, nothing sent.
func sendKept(ctx context.Context, history sentMessageKeeper, client integrationsDomain.EvolutionAPIClient, e mcDomain.SentEmail, phone, text string) error {
	send := func(ctx context.Context) error { return client.SendText(ctx, phone, text) }
	if history == nil {
		return send(ctx)
	}
	e.Channel, e.Recipient, e.HTMLBody = messaging.ChannelWhatsApp, phone, mcDomain.TextBody(text)
	if err := history.Keep(ctx, e, send); err != nil && !errors.Is(err, mcDomain.ErrSentEmailDuplicate) {
		return err
	}
	return nil
}
