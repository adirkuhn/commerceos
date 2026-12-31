package messagecenter

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// Composer writes an email from the shop's Message Center template of
// key (ComposeDocumentEmailUseCase.Template).
type Composer interface {
	Template(ctx context.Context, key string, lang locale.Locale, values map[string]any) (*DocumentEmail, error)
}

// SelfSentEmail is the email of template key (#409) to to, in lang, with
// values: what the shop's site, the customer pages and the like send
// themselves, no rule. The sent-message history keeps it with the values
// named in notKept (working links: sign-in, confirmation) replaced by
// messaging.LinkNotKept, so no one reading it there can use them.
func SelfSentEmail(ctx context.Context, c Composer, key string, lang locale.Locale, to string, values map[string]any, notKept ...string) (messaging.Message, error) {
	sent, err := c.Template(ctx, key, lang, values)
	if err != nil {
		return messaging.Message{}, fmt.Errorf("selfSentEmail %s: %w", key, err)
	}
	msg := messaging.Message{Channel: messaging.ChannelEmail, To: to, Subject: sent.Subject, HTMLBody: sent.HTML, Body: sent.Text}
	if len(notKept) == 0 {
		return msg, nil
	}
	safe := make(map[string]any, len(values))
	for k, v := range values {
		safe[k] = v
	}
	for _, k := range notKept {
		safe[k] = messaging.LinkNotKept
	}
	kept, err := c.Template(ctx, key, lang, safe)
	if err != nil {
		return messaging.Message{}, fmt.Errorf("selfSentEmail %s: %w", key, err)
	}
	msg.Kept.Body = kept.HTML
	return msg, nil
}
