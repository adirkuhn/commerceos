package messagecenter_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// fakeComposer writes "<key> <lang> <link>" so a test sees what it was
// asked for.
type fakeComposer struct {
	err error
}

func (f fakeComposer) Template(_ context.Context, key string, lang locale.Locale, values map[string]any) (*mcDomain.DocumentEmail, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &mcDomain.DocumentEmail{Subject: "S " + key, HTML: fmt.Sprintf("<p>%s %s %v</p>", key, lang, values["link"]),
		Text: fmt.Sprintf("%s %v", key, values["link"]), Language: lang}, nil
}

// #409: an email something sends itself is its template, in HTML and
// text; the sent-message history keeps it without its working links.
func TestSelfSentEmail_isTheTemplateKeptWithoutItsLinks(t *testing.T) {
	msg, err := appmc.SelfSentEmail(context.Background(), fakeComposer{}, mcDomain.DefaultSignInLink, locale.Dutch, "ana@example.com",
		map[string]any{"link": "https://shop.example/s/secret"}, "link")

	require.NoError(t, err)
	assert.Equal(t, messaging.ChannelEmail, msg.Channel)
	assert.Equal(t, "ana@example.com", msg.To)
	assert.Equal(t, "S sign_in_link", msg.Subject)
	assert.Equal(t, "<p>sign_in_link nl https://shop.example/s/secret</p>", msg.HTMLBody)
	assert.Equal(t, "sign_in_link https://shop.example/s/secret", msg.Body)
	assert.Equal(t, "<p>sign_in_link nl "+messaging.LinkNotKept+"</p>", msg.Kept.Body)
}

func TestSelfSentEmail_withoutLinksKeepsWhatWasSent(t *testing.T) {
	msg, err := appmc.SelfSentEmail(context.Background(), fakeComposer{}, mcDomain.DefaultEmailChangedNotice, locale.English, "a@example.com", nil)

	require.NoError(t, err)
	assert.Empty(t, msg.Kept.Body)
}

func TestSelfSentEmail_aTemplateThatCannotBeWrittenIsAnError(t *testing.T) {
	_, err := appmc.SelfSentEmail(context.Background(), fakeComposer{err: errors.New("db down")}, mcDomain.DefaultSignInLink, locale.English, "a@example.com", nil)

	assert.ErrorContains(t, err, "db down")
}
