package messagecenter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// #409 phase 2: the quote, online quote, signed quote and order
// confirmation emails are Message Center templates too, sent by the
// quotes and the orders themselves.
func TestQuoteAndOrderEmails_AreBuiltInTemplatesWithoutARule(t *testing.T) {
	want := map[string]struct {
		sentWith string
		category Category
	}{
		DefaultQuote: {SentWithQuotes, CategoryQuotes}, DefaultQuoteOnline: {SentWithQuotes, CategoryQuotes},
		DefaultQuoteSigned: {SentWithQuotes, CategoryQuotes}, DefaultOrderDocument: {SentWithOrders, CategoryPurchase},
	}
	for _, lang := range Languages {
		for key, w := range want {
			d := documentDefault(t, key, lang)
			assert.Equal(t, w.sentWith, d.SentWith, key)
			assert.Equal(t, w.category, d.Template.Category, key)
			assert.Contains(t, d.Template.Body, "{{brand_color}}", "the shop's look")
			assert.NotEmpty(t, d.Template.TextBody)
			trigger, _, ok := DocumentTriggerFor(key)
			require.True(t, ok)
			assert.Equal(t, trigger, d.TriggerSubject)
			assert.True(t, IsDocumentEmail(key))
			tr, _ := TriggerFor(trigger)
			assert.Equal(t, w.sentWith, tr.SentWith)
			assert.False(t, ValidTriggerSubject(trigger), "no rule fires on it")
		}
	}
	assert.True(t, CategoryQuotes.Valid())
}

func TestQuoteEmail_NamesTheQuoteAndGreetsByFirstName(t *testing.T) {
	d := documentDefault(t, DefaultQuote, locale.Dutch)
	data := map[string]any{"quote_number": "Q-0007", "amount": "€ 50,00", "valid_until": "31/01/2027", "customer_first_name": "Jan", "store_name": "Winkel"}

	assert.Equal(t, "Offerte Q-0007 van Winkel", render(d.Template.Subject, data))
	assert.Equal(t, "Hoi Jan,\n\nIn de bijlage vind je onze offerte Q-0007 van € 50,00, geldig tot 31/01/2027. Laat het ons weten als je vragen hebt.\n\nWinkel",
		render(d.Template.TextBody, data))

	delete(data, "valid_until")
	assert.NotContains(t, render(d.Template.TextBody, data), "geldig tot", "no date, no words for it")
}

func TestQuoteOnlineEmail_HasTheLinkAsAButtonInTheShopsColour(t *testing.T) {
	d := documentDefault(t, DefaultQuoteOnline, locale.English)
	data := map[string]any{"quote_number": "Q-0007", "amount": "€ 50,00", "link": "https://shop.example/q/abc", "brand_color": "#123456", "store_name": "Shop"}

	body := render(d.Template.Body, data)
	assert.Contains(t, body, `href="https://shop.example/q/abc"`)
	assert.Contains(t, body, "background:#123456")
	assert.Contains(t, body, "View and answer the quote")
	assert.Contains(t, render(d.Template.TextBody, data), "https://shop.example/q/abc", "the plain text has the link too")
}

func TestQuoteSignedAndOrderDocument(t *testing.T) {
	s := documentDefault(t, DefaultQuoteSigned, locale.Portuguese)
	data := map[string]any{"quote_number": "Q-0007", "amount": "€ 50,00", "store_name": "Loja", "order_number": "CO-1001", "customer_first_name": "Ana"}
	assert.Equal(t, "Orçamento assinado Q-0007 de Loja", render(s.Template.Subject, data))
	assert.Contains(t, render(s.Template.TextBody, data), "O orçamento Q-0007 de € 50,00 foi aceito online.")

	o := documentDefault(t, DefaultOrderDocument, locale.English)
	assert.Equal(t, "Order confirmation #CO-1001 from Loja", render(o.Template.Subject, data))
	assert.Equal(t, "Hi Ana,\n\nThank you for your order. The confirmation of order #CO-1001 for € 50,00 is attached.\n\nLoja", render(o.Template.TextBody, data))
}

// Each document email names what sends it, so the Message Center says so.
func TestDocumentTriggerFor_namesWhatSendsIt(t *testing.T) {
	for key, want := range map[string]string{
		DefaultInvoiceDue: SentWithInvoices, DefaultQuote: SentWithQuotes, DefaultQuoteSigned: SentWithQuotes, DefaultOrderDocument: SentWithOrders,
	} {
		_, sentWith, ok := DocumentTriggerFor(key)
		if !ok || sentWith != want {
			t.Errorf("%s: sent with %q, want %q", key, sentWith, want)
		}
	}
}
