package messagecenter

import (
	"html"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

func documentDefault(t *testing.T, key string, lang locale.Locale) DefaultTemplate {
	t.Helper()
	d, ok := DefaultTemplateFor(key, lang)
	require.True(t, ok, key)
	return d
}

// #409: the invoice emails are Message Center templates, sent by the
// invoices themselves, in every language.
func TestDocumentEmails_AreBuiltInTemplatesWithoutARule(t *testing.T) {
	for _, lang := range Languages {
		for _, key := range []string{DefaultInvoiceDue, DefaultInvoicePaid, DefaultCreditNote, DefaultInvoiceReminder} {
			d := documentDefault(t, key, lang)
			assert.Equal(t, SentWithInvoices, d.SentWith, key)
			assert.Equal(t, CategoryInvoices, d.Template.Category)
			assert.Equal(t, []messaging.Channel{messaging.ChannelEmail}, d.Template.Channels)
			assert.Contains(t, d.Template.Body, "{{brand_color}}", "the shop's look")
			assert.NotEmpty(t, d.Template.TextBody, "a plain-text version")
			trigger, _, ok := DocumentTriggerFor(key)
			require.True(t, ok)
			assert.Equal(t, trigger, d.TriggerSubject)
			assert.Len(t, d.Template.Translations, len(Languages)-1)
		}
	}
}

func TestDocumentTriggers_PreviewButNoRuleFiresOnThem(t *testing.T) {
	for _, subject := range []string{TriggerInvoiceDue, TriggerInvoicePaid, TriggerCreditNote, TriggerInvoiceReminder} {
		tr, ok := TriggerFor(subject)
		require.True(t, ok, subject)
		assert.Equal(t, SentWithInvoices, tr.SentWith)
		assert.False(t, ValidTriggerSubject(subject), "a rule would send the email twice")
		assert.Contains(t, tr.SampleData(), "order_number")
	}
	assert.True(t, ValidTriggerSubject("oms.sales_order.status_changed"))
}

func render(tpl string, data map[string]any) string { return Render(tpl, data, html.EscapeString) }

func TestInvoicePaid_NamesTheOrderAndTheFirstName(t *testing.T) {
	d := documentDefault(t, DefaultInvoicePaid, locale.Portuguese)
	data := map[string]any{"order_number": "4512", "customer_first_name": "Ana", "invoice_number": "2026-0042", "store_name": "Loja"}

	assert.Equal(t, "Fatura do seu pedido #4512", render(d.Template.Subject, data))
	assert.Equal(t, "Olá Ana,\n\nA fatura (documento fiscal) do seu pedido #4512 está em anexo. Ela já foi paga, então não há mais nada a fazer. Obrigado!\n\nLoja",
		render(d.Template.TextBody, data))
	assert.Contains(t, render(d.Template.Body, data), "Olá Ana,")
	assert.NotContains(t, render(d.Template.Body, data), "2026-0042", "the invoice number stays on the PDF")

	en := documentDefault(t, DefaultInvoicePaid, locale.English)
	assert.Equal(t, "Invoice for your order #4512", render(en.Template.Subject, data))
	assert.Contains(t, render(en.Template.TextBody, data), "The invoice for your order #4512 is attached. It is already paid, so there is nothing left to do. Thank you!")
}

func TestInvoiceWithoutOrder_NamesTheInvoiceAndGreetsWithoutName(t *testing.T) {
	d := documentDefault(t, DefaultInvoiceDue, locale.English)
	data := map[string]any{"order_number": "", "customer_first_name": "", "invoice_number": "2026-0042", "invoice_date": "10/12/2026",
		"amount": "€ 10,00", "unpaid": "€ 10,00", "due_date": "24/12/2026", "iban": "NL00", "account_holder": "Shop", "payment_reference": "RF1", "store_name": "Shop"}

	subject := render(d.Template.Subject, data)
	text := render(d.Template.TextBody, data)
	assert.Equal(t, "Invoice 2026-0042 from Shop", subject)
	assert.NotContains(t, subject+text, "#")
	assert.Equal(t, "Hi,\n\nInvoice 2026-0042 of 10/12/2026 for € 10,00 is attached. Please pay € 10,00 by 24/12/2026 to NL00 (Shop), mentioning RF1. Thank you!\n\nShop", text)
}

func TestCreditNoteAndReminder_NameTheOrder(t *testing.T) {
	data := map[string]any{"order_number": "4512", "credit_note_number": "2026-0043", "credited_invoice_number": "2026-0042", "amount": "€ 4,99"}
	c := documentDefault(t, DefaultCreditNote, locale.Dutch)
	assert.Equal(t, "Creditnota voor je bestelling #4512", render(c.Template.Subject, data))
	assert.Contains(t, render(c.Template.TextBody, data), "Hiermee crediteren we € 4,99 van factuur 2026-0042.")

	r := documentDefault(t, DefaultInvoiceReminder, locale.English)
	assert.Equal(t, "Reminder: the invoice for your order #4512 is still open", render(r.Template.Subject, data))
}

func TestTextEmailLayout_PutsAWrittenMessageInTheShopsFrame(t *testing.T) {
	frame := render(TextEmailLayout(), map[string]any{"store_name": "Shop & Co", "brand_color": "#123456", "brand_text_color": "#ffffff"})
	out := WithMessage(frame, "Hello {{x}} <b>,\n\nPay soon.\nThanks", html.EscapeString)

	assert.Contains(t, out, "background-color:#123456")
	assert.Contains(t, out, "Shop &amp; Co")
	assert.Contains(t, out, "Hello {{x}} &lt;b&gt;,</p>", "a written message is never read as a template")
	assert.Contains(t, out, "Pay soon.<br>Thanks")
	assert.NotContains(t, out, `<p style="margin:0 0 12px"></p>`, "no empty greeting")
}
