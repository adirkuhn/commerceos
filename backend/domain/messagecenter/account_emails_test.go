package messagecenter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// #409 phase 3: the sign-in link, the newsletter confirmation, the email
// change's two emails and the WhatsApp link are Message Center templates
// too, sent by the shop's site and the customer pages.
func TestAccountEmails_AreBuiltInTemplatesWithoutARule(t *testing.T) {
	want := map[string]string{
		DefaultSignInLink: SentWithStorefront, DefaultNewsletterConfirmation: SentWithStorefront,
		DefaultEmailChangeConfirm: SentWithCustomers, DefaultEmailChangedNotice: SentWithCustomers, DefaultWhatsAppLink: SentWithCustomers,
	}
	for _, lang := range Languages {
		for key, sentWith := range want {
			d := documentDefault(t, key, lang)
			assert.Equal(t, sentWith, d.SentWith, key)
			assert.Equal(t, CategoryAccount, d.Template.Category, key)
			assert.Contains(t, d.Template.Body, "{{brand_color}}", "the shop's look")
			assert.NotEmpty(t, d.Template.Name, key)
			trigger, s, ok := SelfSentEmailFor(key)
			require.True(t, ok, key)
			assert.Equal(t, sentWith, s)
			tr, ok := TriggerFor(trigger)
			require.True(t, ok, key)
			assert.Equal(t, sentWith, tr.SentWith)
			assert.False(t, ValidTriggerSubject(trigger), "no rule fires on it")
		}
	}
	assert.True(t, CategoryAccount.Valid())
}

func TestSignInLink_IsAButtonAndSaysHowLongItWorks(t *testing.T) {
	d := documentDefault(t, DefaultSignInLink, locale.English)
	data := map[string]any{"link": "https://shop.example/s/abc", "minutes": 15, "store_name": "Shop", "brand_color": "#123456"}

	assert.Equal(t, "Your sign-in link for Shop", render(d.Template.Subject, data))
	body := render(d.Template.Body, data)
	assert.Contains(t, body, `href="https://shop.example/s/abc"`)
	assert.Contains(t, body, "background:#123456")
	assert.Contains(t, body, "expires in 15 minutes")
	assert.Contains(t, render(d.Template.TextBody, data), "https://shop.example/s/abc", "the plain text has the link too")
}

func TestNewsletterConfirmation_HasBothLinks(t *testing.T) {
	d := documentDefault(t, DefaultNewsletterConfirmation, locale.Dutch)
	data := map[string]any{"confirm_link": "https://shop.example/c", "unsubscribe_link": "https://shop.example/u", "days": 7, "store_name": "Winkel"}

	body := render(d.Template.Body, data)
	assert.Contains(t, body, `href="https://shop.example/c"`)
	assert.Contains(t, body, `href="https://shop.example/u"`)
	assert.Contains(t, body, "7 dagen")
	assert.Equal(t, "Bevestig je inschrijving bij Winkel", render(d.Template.Subject, data))
}

func TestEmailChangedNotice_GreetsByFirstNameAndHasNoButton(t *testing.T) {
	d := documentDefault(t, DefaultEmailChangedNotice, locale.Portuguese)
	data := map[string]any{"customer_first_name": "Ana", "new_email": "ana@example.com", "store_name": "Loja"}

	assert.Equal(t, "Olá Ana,\n\nSeu e-mail conosco agora é ana@example.com. As próximas mensagens vão para lá.\n\nSe não foi você que pediu, responda a este e-mail ou fale com a loja.\n\nLoja",
		render(d.Template.TextBody, data))
	assert.NotContains(t, d.Template.Body, "border-radius:6px", "no link, no button")
}
