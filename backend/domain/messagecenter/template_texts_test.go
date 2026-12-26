package messagecenter_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
	mc "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

func portugueseTemplate() mc.MessageTemplate {
	return mc.MessageTemplate{
		Channels: []messaging.Channel{messaging.ChannelEmail, messaging.ChannelWhatsApp},
		Subject:  "Pedido {{order_number}}", Body: "<p>Olá</p>", TextBody: "Olá", TextLanguage: locale.Portuguese,
		Translations: map[locale.Locale]mc.TemplateText{
			locale.English: {Subject: "Order {{order_number}}", Body: "<p>Hello</p>", TextBody: "Hello"},
			// Dutch has an email but no WhatsApp text of its own.
			locale.Dutch: {Subject: "Bestelling {{order_number}}", Body: "<p>Hallo</p>"},
		},
	}
}

func TestTextFor_writesTheWholeMessageInOneLanguage(t *testing.T) {
	tpl := portugueseTemplate()
	for _, tc := range []struct {
		name     string
		want     locale.Locale
		ch       messaging.Channel
		subject  string
		body     string
		usedLang locale.Locale
	}{
		{"english", locale.English, messaging.ChannelEmail, "Order {{order_number}}", "<p>Hello</p>", locale.English},
		{"the shop's own", locale.Portuguese, messaging.ChannelEmail, "Pedido {{order_number}}", "<p>Olá</p>", locale.Portuguese},
		{"unknown is the shop's", "", messaging.ChannelEmail, "Pedido {{order_number}}", "<p>Olá</p>", locale.Portuguese},
		// Plain-text channels fall back to the email body, like BodyFor.
		{"dutch whatsapp from its email body", locale.Dutch, messaging.ChannelWhatsApp, "Bestelling {{order_number}}", "<p>Hallo</p>", locale.Dutch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, used := tpl.TextFor(tc.want, locale.Portuguese, tc.ch)
			assert.Equal(t, tc.usedLang, used)
			assert.Equal(t, tc.subject, text.Subject)
			assert.Equal(t, tc.body, text.Body)
		})
	}
}

func TestTextFor_aMissingTranslationIsTheWholeMessageInTheShopsLanguage(t *testing.T) {
	tpl := portugueseTemplate()
	delete(tpl.Translations, locale.English)

	text, used := tpl.TextFor(locale.English, locale.Portuguese, messaging.ChannelEmail)

	assert.Equal(t, locale.Portuguese, used)
	assert.Equal(t, mc.TemplateText{Subject: "Pedido {{order_number}}", Body: "<p>Olá</p>", TextBody: "Olá"}, text)
}

func TestTextFor_aTranslationWithoutTheChannelsTextFallsBackWhole(t *testing.T) {
	tpl := portugueseTemplate()
	tpl.Translations[locale.Dutch] = mc.TemplateText{TextBody: "Hallo"} // WhatsApp only

	text, used := tpl.TextFor(locale.Dutch, locale.Portuguese, messaging.ChannelEmail)

	assert.Equal(t, locale.Portuguese, used)
	assert.Equal(t, "<p>Olá</p>", text.Body)
}

// A template saved before languages has no TextLanguage: its words are the
// shop's language.
func TestTextFor_aTemplateFromBeforeLanguagesIsInTheShopsLanguage(t *testing.T) {
	old := mc.MessageTemplate{Channels: []messaging.Channel{messaging.ChannelEmail}, Subject: "Pedido", Body: "<p>Olá</p>"}

	text, used := old.TextFor(locale.English, locale.Portuguese, messaging.ChannelEmail)

	assert.Equal(t, locale.Portuguese, used)
	assert.Equal(t, "<p>Olá</p>", text.Body)
	assert.Equal(t, locale.Portuguese, old.LanguageOf(locale.Portuguese))
	assert.Equal(t, []locale.Locale{locale.English, locale.Dutch}, old.Missing(locale.Portuguese))
}

// After the shop changes its language, the template's own words stay in
// the language they were written in.
func TestTextFor_theShopsLanguageChangedSinceTheTemplateWasWritten(t *testing.T) {
	tpl := portugueseTemplate()
	delete(tpl.Translations, locale.Dutch)

	text, used := tpl.TextFor(locale.Dutch, locale.Dutch, messaging.ChannelEmail)

	assert.Equal(t, locale.Portuguese, used, "neither Dutch nor the shop's Dutch: its own Portuguese words")
	assert.Equal(t, "<p>Olá</p>", text.Body)
}

func TestTexts_listsEveryLanguageWithWords(t *testing.T) {
	tpl := portugueseTemplate()
	texts := tpl.Texts(locale.Portuguese)
	assert.Len(t, texts, 3)
	assert.Empty(t, tpl.Missing(locale.Portuguese))
	tpl.Translations[locale.Dutch] = mc.TemplateText{}
	assert.Equal(t, []locale.Locale{locale.Dutch}, tpl.Missing(locale.Portuguese))
}

func TestValidTranslations(t *testing.T) {
	email := []messaging.Channel{messaging.ChannelEmail}

	got, err := mc.ValidTranslations(locale.Portuguese, email, map[locale.Locale]mc.TemplateText{
		locale.English:    {Subject: "Hi", Body: "<p>Hi</p>"},
		locale.Dutch:      {},                                 // missing: dropped
		locale.Portuguese: {Subject: "Oi", Body: "<p>Oi</p>"}, // its own language: the template's words
	})
	require.NoError(t, err)
	assert.Equal(t, map[locale.Locale]mc.TemplateText{locale.English: {Subject: "Hi", Body: "<p>Hi</p>"}}, got)

	_, err = mc.ValidTranslations(locale.Portuguese, email, map[locale.Locale]mc.TemplateText{"de": {Body: "<p>Hallo</p>"}})
	assert.ErrorIs(t, err, mc.ErrTemplateLanguageInvalid)

	_, err = mc.ValidTranslations(locale.Portuguese, email, map[locale.Locale]mc.TemplateText{locale.English: {Subject: "Hi"}})
	assert.ErrorIs(t, err, mc.ErrTemplateBodyRequired)
}
