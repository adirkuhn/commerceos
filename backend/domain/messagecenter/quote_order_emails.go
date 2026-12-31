package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// The quotes' and the orders' document emails (#409 phase 2): a quote to
// read, a quote to answer online (its link a button), a quote signed
// online (to whoever accepted it and to the shop), an order confirmation.
const (
	DefaultQuote         = "quote"
	DefaultQuoteOnline   = "quote_online"
	DefaultQuoteSigned   = "quote_signed"
	DefaultOrderDocument = "order_document"
)

const (
	TriggerQuote         = "documents.quote.email"
	TriggerQuoteOnline   = "documents.quote.email_online"
	TriggerQuoteSigned   = "documents.quote.email_signed"
	TriggerOrderDocument = "documents.sales_order.email"
)

// SentWithQuotes and SentWithOrders mark the templates the quotes and the
// sales orders send themselves.
const (
	SentWithQuotes = "quotes"
	SentWithOrders = "orders"
)

// CategoryQuotes is the quotes' emails' category; the order confirmation
// is listed under CategoryPurchase.
const CategoryQuotes Category = "quotes"

var quoteVariables = []Variable{
	text("customer_name", "Ana Souza"),
	text("customer_first_name", "Ana"),
	text("quote_number", "Q-0007"),
	text("quote_date", "10/12/2026"),
	// valid_until is "" for a quote without an end date.
	text("valid_until", "10/01/2027"),
	text("amount", "€ 250,00"),
}

var quoteOrderTriggers = []Trigger{
	{Subject: TriggerQuote, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithQuotes, EventVariables: quoteVariables},
	{Subject: TriggerQuoteOnline, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithQuotes,
		EventVariables: append(append([]Variable{}, quoteVariables...), text("link", "https://shop.example/q/abc123"))},
	{Subject: TriggerQuoteSigned, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithQuotes, EventVariables: quoteVariables},
	{Subject: TriggerOrderDocument, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithOrders, EventVariables: []Variable{
		text("customer_name", "Ana Souza"), text("customer_first_name", "Ana"), text("order_number", "1001"),
		text("order_date", "10/12/2026"), text("amount", "€ 14,93"),
	}},
}

// quoteLinkLabels name the online quote's button, per language.
var quoteLinkLabels = map[locale.Locale]string{
	locale.English:    "View and answer the quote",
	locale.Dutch:      "Offerte bekijken en beantwoorden",
	locale.Portuguese: "Ver e responder ao orçamento",
}

func quoteLinkLabel(lang locale.Locale) string {
	if l, ok := quoteLinkLabels[lang]; ok {
		return l
	}
	return quoteLinkLabels[locale.English]
}

// linkButton is {{link}} as a button: buttonFor("link", label).
func linkButton(label string) string { return buttonFor("link", label) }

// buttonFor is link variable v as a button in the shop's main colour, with
// the address under it for a mail program that shows no buttons; nothing
// when v is empty.
func buttonFor(v, label string) string {
	return `{{#` + v + `}}<p style="margin:0 0 8px"><a href="{{` + v + `}}" style="display:inline-block;padding:10px 18px;border-radius:6px;background:{{brand_color}};color:{{brand_text_color}};text-decoration:none">` +
		label + `</a></p>` + "\n" + `<p style="margin:0 0 16px;font-size:12px;color:#6b7280">{{` + v + `}}</p>{{/` + v + `}}` + "\n"
}

// validUntil is ", valid until <date>" in a language, or nothing for a
// quote without an end date.
func validUntil(words string) string {
	return "{{#valid_until}}, " + words + " {{valid_until}}{{/valid_until}}"
}

var quoteOrderTexts = map[locale.Locale]map[string]messageTexts{
	locale.English: {
		DefaultQuote: {
			name: "Quote", description: "Sent with a quote, by hand or planned. The PDF is attached.",
			subject: "Quote {{quote_number}} from {{store_name}}", heading: "Your quote {{quote_number}}",
			intro: "Please find attached our quote {{quote_number}} for {{amount}}" + validUntil("valid until") + ". Let us know if you have any questions.",
		},
		DefaultQuoteOnline: {
			name: "Quote to answer online", description: "Sent with a quote the customer can accept with a signature or decline online, from the link in it. The PDF is attached.",
			subject: "Quote {{quote_number}} from {{store_name}}", heading: "Your quote {{quote_number}}",
			intro: "Here is quote {{quote_number}} for {{amount}}" + validUntil("valid until") + ". Open it with the button below to read it, and to accept it with your signature or let us know it is not for you.",
		},
		DefaultQuoteSigned: {
			name: "Signed quote", description: "Sent when a quote is accepted online, to whoever accepted it and to the shop. The signed PDF is attached.",
			subject: "Signed quote {{quote_number}} from {{store_name}}", heading: "Quote {{quote_number}} accepted",
			intro: "Quote {{quote_number}} for {{amount}} was accepted online. Attached is the quote with its signatures.",
		},
		DefaultOrderDocument: {
			name: "Order confirmation (PDF)", description: "Sent with a sales order's confirmation, by hand or planned. The PDF is attached.",
			subject: "Order confirmation #{{order_number}} from {{store_name}}", heading: "Your order #{{order_number}}",
			intro: "Thank you for your order. The confirmation of order #{{order_number}} for {{amount}} is attached.",
		},
	},
	locale.Dutch: {
		DefaultQuote: {
			name: "Offerte", description: "Verstuurd met een offerte, met de hand of ingepland. De pdf zit in de bijlage.",
			subject: "Offerte {{quote_number}} van {{store_name}}", heading: "Je offerte {{quote_number}}",
			intro: "In de bijlage vind je onze offerte {{quote_number}} van {{amount}}" + validUntil("geldig tot") + ". Laat het ons weten als je vragen hebt.",
		},
		DefaultQuoteOnline: {
			name: "Offerte om online te beantwoorden", description: "Verstuurd met een offerte die de klant via de link online met een handtekening accepteert of afwijst. De pdf zit in de bijlage.",
			subject: "Offerte {{quote_number}} van {{store_name}}", heading: "Je offerte {{quote_number}}",
			intro: "Hierbij offerte {{quote_number}} voor {{amount}}" + validUntil("geldig tot") + ". Via de knop hieronder kun je hem bekijken en met je handtekening akkoord geven, of laten weten dat hij niet past.",
		},
		DefaultQuoteSigned: {
			name: "Ondertekende offerte", description: "Verstuurd als een offerte online is geaccepteerd, aan wie hem accepteerde en aan de winkel. De ondertekende pdf zit in de bijlage.",
			subject: "Ondertekende offerte {{quote_number}} van {{store_name}}", heading: "Offerte {{quote_number}} geaccepteerd",
			intro: "Offerte {{quote_number}} van {{amount}} is online geaccepteerd. In de bijlage vind je de offerte met de handtekeningen.",
		},
		DefaultOrderDocument: {
			name: "Orderbevestiging (pdf)", description: "Verstuurd met de bevestiging van een verkooporder, met de hand of ingepland. De pdf zit in de bijlage.",
			subject: "Orderbevestiging #{{order_number}} van {{store_name}}", heading: "Je bestelling #{{order_number}}",
			intro: "Bedankt voor je bestelling. In de bijlage vind je de bevestiging van bestelling #{{order_number}} van {{amount}}.",
		},
	},
	locale.Portuguese: {
		DefaultQuote: {
			name: "Orçamento", description: "Enviado com um orçamento, manualmente ou agendado. O PDF vai em anexo.",
			subject: "Orçamento {{quote_number}} de {{store_name}}", heading: "Seu orçamento {{quote_number}}",
			intro: "Segue em anexo nosso orçamento {{quote_number}} de {{amount}}" + validUntil("válido até") + ". Fale conosco se tiver alguma dúvida.",
		},
		DefaultQuoteOnline: {
			name: "Orçamento para responder online", description: "Enviado com um orçamento que o cliente aceita com assinatura ou recusa online, pelo link. O PDF vai em anexo.",
			subject: "Orçamento {{quote_number}} de {{store_name}}", heading: "Seu orçamento {{quote_number}}",
			intro: "Segue o orçamento {{quote_number}} no valor de {{amount}}" + validUntil("válido até") + ". Abra-o pelo botão abaixo para lê-lo e aceitá-lo com a sua assinatura, ou nos dizer que não é para você.",
		},
		DefaultQuoteSigned: {
			name: "Orçamento assinado", description: "Enviado quando um orçamento é aceito online, a quem o aceitou e à loja. O PDF assinado vai em anexo.",
			subject: "Orçamento assinado {{quote_number}} de {{store_name}}", heading: "Orçamento {{quote_number}} aceito",
			intro: "O orçamento {{quote_number}} de {{amount}} foi aceito online. Segue em anexo o orçamento com as assinaturas.",
		},
		DefaultOrderDocument: {
			name: "Confirmação do pedido (PDF)", description: "Enviado com a confirmação de um pedido de venda, manualmente ou agendado. O PDF vai em anexo.",
			subject: "Confirmação do pedido #{{order_number}} de {{store_name}}", heading: "Seu pedido #{{order_number}}",
			intro: "Obrigado pelo seu pedido. Segue em anexo a confirmação do pedido #{{order_number}} de {{amount}}.",
		},
	},
}
