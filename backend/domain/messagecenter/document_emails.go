package messagecenter

import (
	"strings"

	"github.com/adirkuhn/commerceos/domain/locale"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// Document emails (#409) are the emails CommerceOS sends with a document
// attached: an invoice, a credit note, a payment reminder, a quote (to
// read, or to answer online, or signed), an order confirmation. Their
// texts are Message Center templates like every other email, but no
// automation rule sends them: the document's send (by hand, by an order
// rule, planned) or its workflow's reminders do, with the PDF. A workflow
// may still have a text of its own for some, which then goes instead.

// DocumentEmail is a document email ready to go: subject, HTML in the
// shop's look and its plain-text version, and the language its words are
// in.
type DocumentEmail struct {
	Subject  string
	HTML     string
	Text     string
	Language locale.Locale
}

// Keys of the built-in document email templates.
const (
	DefaultInvoiceDue      = "invoice_due"
	DefaultInvoicePaid     = "invoice_paid"
	DefaultCreditNote      = "credit_note"
	DefaultInvoiceReminder = "invoice_reminder"
)

// The document emails' triggers: what their templates preview with and
// offer as variables. They are no events, and no rule fires on them.
const (
	TriggerInvoiceDue      = "documents.invoice.email_due"
	TriggerInvoicePaid     = "documents.invoice.email_paid"
	TriggerCreditNote      = "documents.credit_note.email"
	TriggerInvoiceReminder = "documents.invoice.email_reminder"
)

// SentWithInvoices marks a template the invoices send themselves
// (DefaultTemplate.SentWith, Trigger.SentWith).
const SentWithInvoices = "invoices"

// CategoryInvoices is the document emails' category.
const CategoryInvoices Category = "invoices"

var invoiceVariables = []Variable{
	text("customer_name", "Ana Souza"),
	text("customer_first_name", "Ana"),
	// order_number is "" for an invoice without an order (made by hand,
	// recurring, or for several orders): the texts name the invoice then.
	text("order_number", "1001"),
	text("invoice_number", "2026-0042"),
	text("invoice_date", "10/12/2026"),
	text("due_date", "24/12/2026"),
	text("amount", "€ 14,93"),
	text("unpaid", "€ 14,93"),
	text("payment_reference", "RF18 5390 0754 7034"),
	text("iban", "NL91 ABNA 0417 1643 00"),
	text("account_holder", "Example Shop BV"),
}

func invoiceVariablesWith(extra ...Variable) []Variable {
	return append(append([]Variable{}, invoiceVariables...), extra...)
}

// SelfSentTriggers are the triggers of every email something sends
// itself (no rule): the invoices', the quotes' and the orders', the
// account emails', the supplier issues'.
var SelfSentTriggers = concat(invoiceTriggers, quoteOrderTriggers, accountTriggers, supplierIssueTriggers, staffNotificationTriggers)

func concat[T any](lists ...[]T) []T {
	var out []T
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

var invoiceTriggers = []Trigger{
	{Subject: TriggerInvoiceDue, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithInvoices, EventVariables: invoiceVariables},
	{Subject: TriggerInvoicePaid, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithInvoices, EventVariables: invoiceVariables},
	{Subject: TriggerCreditNote, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithInvoices, EventVariables: []Variable{
		text("customer_name", "Ana Souza"), text("customer_first_name", "Ana"), text("order_number", "1001"),
		text("credit_note_number", "2026-0043"), text("credited_invoice_number", "2026-0042"),
		text("invoice_date", "12/12/2026"), text("amount", "€ 4,99"),
	}},
	{Subject: TriggerInvoiceReminder, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithInvoices,
		EventVariables: invoiceVariablesWith(text("reminder_count", 1), text("days_overdue", 7))},
}

// documentEmail is one email something sends itself: its template's key,
// the trigger it previews with, what sends it and the category it is
// listed under.
type documentEmail struct {
	key, trigger, sentWith string
	category               Category
}

// documentEmails are the document emails in the order a gallery shows
// them.
var documentEmails = []documentEmail{
	{DefaultInvoiceDue, TriggerInvoiceDue, SentWithInvoices, CategoryInvoices},
	{DefaultInvoicePaid, TriggerInvoicePaid, SentWithInvoices, CategoryInvoices},
	{DefaultCreditNote, TriggerCreditNote, SentWithInvoices, CategoryInvoices},
	{DefaultInvoiceReminder, TriggerInvoiceReminder, SentWithInvoices, CategoryInvoices},
	{DefaultQuote, TriggerQuote, SentWithQuotes, CategoryQuotes},
	{DefaultQuoteOnline, TriggerQuoteOnline, SentWithQuotes, CategoryQuotes},
	{DefaultQuoteSigned, TriggerQuoteSigned, SentWithQuotes, CategoryQuotes},
	{DefaultOrderDocument, TriggerOrderDocument, SentWithOrders, CategoryPurchase},
}

// selfSentEmails are every email something sends itself, no rule: the
// document emails, the account emails, the supplier issues email.
var selfSentEmails = concat(documentEmails, accountEmails, supplierIssueEmails, staffNotificationEmails)

// selfSentByKey: each of selfSentEmails by its template's key.
var selfSentByKey = func() map[string]documentEmail {
	out := make(map[string]documentEmail, len(selfSentEmails))
	for _, e := range selfSentEmails {
		out[e.key] = e
	}
	return out
}()

// SelfSentEmailFor is the trigger of the email of template key and what
// sends it (SentWithInvoices, ...); ok false for a key a rule sends.
func SelfSentEmailFor(key string) (trigger, sentWith string, ok bool) {
	e, ok := selfSentByKey[key]
	return e.trigger, e.sentWith, ok
}

// IsSelfSentEmail reports whether template key is an email something
// sends itself.
func IsSelfSentEmail(key string) bool {
	_, ok := selfSentByKey[key]
	return ok
}

// orderOr is withOrder when the document has an order number, else
// without: never an empty "#".
func orderOr(withOrder, without string) string {
	return "{{#order_number}}" + withOrder + "{{/order_number}}{{^order_number}}" + without + "{{/order_number}}"
}

// firstNameGreeting greets by first name, or without one (a company, a
// walk-in customer): "Hi Ana," or "Hi,".
func firstNameGreeting(hi string) string {
	return hi + "{{#customer_first_name}} {{customer_first_name}}{{/customer_first_name}},"
}

// documentTexts are the document emails' words in one language, by key.
type documentTexts struct {
	greeting string
	texts    map[string]messageTexts
}

// docText is the plain text of a document email: the greeting, the intro,
// the shop's name -- what the send form offers to change.
func docText(greeting, intro string) string {
	return greeting + "\n\n" + intro + "\n\n{{store_name}}"
}

// newDocumentTexts are the invoices' texts and quotesAndOrders, each with
// its plain text; the online quote's names its link above the shop.
func newDocumentTexts(greeting string, m, quotesAndOrders map[string]messageTexts) documentTexts {
	for k, t := range quotesAndOrders {
		m[k] = t
	}
	for k, t := range m {
		t.text = docText(greeting, t.intro)
		if k == DefaultQuoteOnline {
			t.text = docText(greeting, t.intro+"\n\n{{link}}")
		}
		m[k] = t
	}
	return documentTexts{greeting: greeting, texts: m}
}

var documentTextsByLocale = map[locale.Locale]documentTexts{
	locale.English: newDocumentTexts(firstNameGreeting("Hi"), quoteOrderTexts[locale.English], map[string]messageTexts{
		DefaultInvoiceDue: {
			name: "Invoice", description: "Sent with an invoice that is still to be paid -- by hand, by an order rule or when planned: the amount, the due date and how to pay. The PDF is attached.",
			subject: orderOr("Invoice for your order #{{order_number}}", "Invoice {{invoice_number}} from {{store_name}}"),
			heading: orderOr("Your invoice for order #{{order_number}}", "Invoice {{invoice_number}}"),
			intro: orderOr("The invoice for your order #{{order_number}} is attached.", "Invoice {{invoice_number}} of {{invoice_date}} for {{amount}} is attached.") +
				" Please pay {{unpaid}} by {{due_date}} to {{iban}} ({{account_holder}}), mentioning {{payment_reference}}. Thank you!",
		},
		DefaultInvoicePaid: {
			name: "Invoice (paid)", description: "Sent with an invoice that has nothing left to pay, such as an order paid at checkout. The PDF is attached.",
			subject: orderOr("Invoice for your order #{{order_number}}", "Invoice {{invoice_number}} from {{store_name}} (paid)"),
			heading: orderOr("Your invoice for order #{{order_number}}", "Invoice {{invoice_number}}"),
			intro: orderOr("The invoice for your order #{{order_number}} is attached.", "Invoice {{invoice_number}} of {{invoice_date}} for {{amount}} is attached.") +
				" It is already paid, so there is nothing left to do. Thank you!",
		},
		DefaultCreditNote: {
			name: "Credit note", description: "Sent with a credit note. The PDF is attached.",
			subject: orderOr("Credit note for your order #{{order_number}}", "Credit note {{credit_note_number}} from {{store_name}}"),
			heading: orderOr("Your credit note for order #{{order_number}}", "Credit note {{credit_note_number}}"),
			intro: orderOr("The credit note for your order #{{order_number}} is attached.", "Credit note {{credit_note_number}} of {{invoice_date}} is attached.") +
				" It credits {{amount}}{{#credited_invoice_number}} of invoice {{credited_invoice_number}}{{/credited_invoice_number}}.",
		},
		DefaultInvoiceReminder: {
			name: "Payment reminder", description: "Sent when an invoice is overdue, by its workflow's reminders or by hand. The PDF is attached.",
			subject: orderOr("Reminder: the invoice for your order #{{order_number}} is still open", "Reminder: invoice {{invoice_number}} is still open"),
			heading: orderOr("The invoice for your order #{{order_number}} is still open", "Invoice {{invoice_number}} is still open"),
			intro: orderOr("The invoice for your order #{{order_number}}", "Invoice {{invoice_number}}") +
				" of {{invoice_date}} was due on {{due_date}}, and {{unpaid}} of it is still open. Could you pay it to {{iban}} ({{account_holder}}), mentioning {{payment_reference}}? If you have paid in the meantime, please ignore this message.",
		},
	}),
	locale.Portuguese: newDocumentTexts(firstNameGreeting("Olá"), quoteOrderTexts[locale.Portuguese], map[string]messageTexts{
		DefaultInvoiceDue: {
			name: "Fatura", description: "Enviado com uma fatura ainda a pagar -- manualmente, por uma regra de pedido ou agendado: o valor, o vencimento e como pagar. O PDF vai em anexo.",
			subject: orderOr("Fatura do seu pedido #{{order_number}}", "Fatura {{invoice_number}} de {{store_name}}"),
			heading: orderOr("Sua fatura do pedido #{{order_number}}", "Fatura {{invoice_number}}"),
			intro: orderOr("A fatura (documento fiscal) do seu pedido #{{order_number}} está em anexo.", "A fatura {{invoice_number}} de {{invoice_date}} no valor de {{amount}} está em anexo.") +
				" Agradecemos o pagamento de {{unpaid}} até {{due_date}} para {{iban}} ({{account_holder}}), mencionando {{payment_reference}}. Obrigado!",
		},
		DefaultInvoicePaid: {
			name: "Fatura (paga)", description: "Enviado com uma fatura sem nada a pagar, como um pedido pago no checkout. O PDF vai em anexo.",
			subject: orderOr("Fatura do seu pedido #{{order_number}}", "Fatura {{invoice_number}} de {{store_name}} (paga)"),
			heading: orderOr("Sua fatura do pedido #{{order_number}}", "Fatura {{invoice_number}}"),
			intro: orderOr("A fatura (documento fiscal) do seu pedido #{{order_number}} está em anexo.", "A fatura {{invoice_number}} de {{invoice_date}} no valor de {{amount}} está em anexo.") +
				" Ela já foi paga, então não há mais nada a fazer. Obrigado!",
		},
		DefaultCreditNote: {
			name: "Nota de crédito", description: "Enviado com uma nota de crédito. O PDF vai em anexo.",
			subject: orderOr("Nota de crédito do seu pedido #{{order_number}}", "Nota de crédito {{credit_note_number}} de {{store_name}}"),
			heading: orderOr("Sua nota de crédito do pedido #{{order_number}}", "Nota de crédito {{credit_note_number}}"),
			intro: orderOr("A nota de crédito do seu pedido #{{order_number}} está em anexo.", "A nota de crédito {{credit_note_number}} de {{invoice_date}} está em anexo.") +
				" Ela credita {{amount}}{{#credited_invoice_number}} da fatura {{credited_invoice_number}}{{/credited_invoice_number}}.",
		},
		DefaultInvoiceReminder: {
			name: "Lembrete de pagamento", description: "Enviado quando uma fatura está vencida, pelos lembretes do fluxo ou manualmente. O PDF vai em anexo.",
			subject: orderOr("Lembrete: a fatura do seu pedido #{{order_number}} ainda está em aberto", "Lembrete: a fatura {{invoice_number}} ainda está em aberto"),
			heading: orderOr("A fatura do seu pedido #{{order_number}} ainda está em aberto", "A fatura {{invoice_number}} ainda está em aberto"),
			intro: orderOr("A fatura do seu pedido #{{order_number}}", "A fatura {{invoice_number}}") +
				" de {{invoice_date}} venceu em {{due_date}}, e ainda há {{unpaid}} em aberto. Poderia pagar para {{iban}} ({{account_holder}}), mencionando {{payment_reference}}? Se já pagou, por favor desconsidere esta mensagem.",
		},
	}),
	locale.Dutch: newDocumentTexts(firstNameGreeting("Hoi"), quoteOrderTexts[locale.Dutch], map[string]messageTexts{
		DefaultInvoiceDue: {
			name: "Factuur", description: "Verstuurd met een factuur die nog betaald moet worden -- met de hand, door een orderregel of ingepland: het bedrag, de vervaldatum en hoe te betalen. De pdf zit in de bijlage.",
			subject: orderOr("Factuur voor je bestelling #{{order_number}}", "Factuur {{invoice_number}} van {{store_name}}"),
			heading: orderOr("Je factuur voor bestelling #{{order_number}}", "Factuur {{invoice_number}}"),
			intro: orderOr("De factuur van je bestelling #{{order_number}} zit in de bijlage.", "Factuur {{invoice_number}} van {{invoice_date}} voor {{amount}} zit in de bijlage.") +
				" Graag ontvangen we {{unpaid}} vóór {{due_date}} op {{iban}} ({{account_holder}}), onder vermelding van {{payment_reference}}. Dank je wel!",
		},
		DefaultInvoicePaid: {
			name: "Factuur (betaald)", description: "Verstuurd met een factuur waarop niets meer te betalen is, zoals een bestelling betaald bij het afrekenen. De pdf zit in de bijlage.",
			subject: orderOr("Factuur voor je bestelling #{{order_number}}", "Factuur {{invoice_number}} van {{store_name}} (betaald)"),
			heading: orderOr("Je factuur voor bestelling #{{order_number}}", "Factuur {{invoice_number}}"),
			intro: orderOr("De factuur van je bestelling #{{order_number}} zit in de bijlage.", "Factuur {{invoice_number}} van {{invoice_date}} voor {{amount}} zit in de bijlage.") +
				" Deze is al betaald, je hoeft dus niets meer te doen. Dank je wel!",
		},
		DefaultCreditNote: {
			name: "Creditnota", description: "Verstuurd met een creditnota. De pdf zit in de bijlage.",
			subject: orderOr("Creditnota voor je bestelling #{{order_number}}", "Creditnota {{credit_note_number}} van {{store_name}}"),
			heading: orderOr("Je creditnota voor bestelling #{{order_number}}", "Creditnota {{credit_note_number}}"),
			intro: orderOr("De creditnota van je bestelling #{{order_number}} zit in de bijlage.", "Creditnota {{credit_note_number}} van {{invoice_date}} zit in de bijlage.") +
				" Hiermee crediteren we {{amount}}{{#credited_invoice_number}} van factuur {{credited_invoice_number}}{{/credited_invoice_number}}.",
		},
		DefaultInvoiceReminder: {
			name: "Betalingsherinnering", description: "Verstuurd als een factuur te laat is, door de herinneringen van de workflow of met de hand. De pdf zit in de bijlage.",
			subject: orderOr("Herinnering: de factuur van je bestelling #{{order_number}} staat nog open", "Herinnering: factuur {{invoice_number}} staat nog open"),
			heading: orderOr("De factuur van je bestelling #{{order_number}} staat nog open", "Factuur {{invoice_number}} staat nog open"),
			intro: orderOr("De factuur van je bestelling #{{order_number}}", "Factuur {{invoice_number}}") +
				" van {{invoice_date}} had op {{due_date}} betaald moeten zijn, en er staat nog {{unpaid}} open. Wil je dit overmaken naar {{iban}} ({{account_holder}}) onder vermelding van {{payment_reference}}? Heb je inmiddels betaald, dan kun je dit bericht negeren.",
		},
	}),
}

// documentDefaults is every document email in lang, words in lang only,
// in the shop's layout; no rule sends them.
func documentDefaults(lang locale.Locale, layout layoutTexts) []DefaultTemplate {
	texts, ok := documentTextsByLocale[lang]
	if !ok {
		texts = documentTextsByLocale[locale.English]
	}
	layout.greeting = texts.greeting
	out := make([]DefaultTemplate, 0, len(documentEmails))
	for _, e := range documentEmails {
		m := texts.texts[e.key]
		content := heading(m.heading) + paragraph(m.intro)
		if e.key == DefaultQuoteOnline {
			content += linkButton(quoteLinkLabel(lang))
		}
		out = append(out, selfSentDefault(e, m.name, m.description, m.subject, emailLayout(layout, content), m.text))
	}
	return out
}

// selfSentDefault is the built-in template of e: an email, no rule.
func selfSentDefault(e documentEmail, name, description, subject, body, text string) DefaultTemplate {
	return DefaultTemplate{Key: e.key, TriggerSubject: e.trigger, Description: description, SentWith: e.sentWith,
		Template: MessageTemplate{
			Name: name, Category: e.category, Channels: []messaging.Channel{messaging.ChannelEmail},
			Subject: subject, Body: body, TextBody: text, DefaultKey: e.key, Enabled: true,
		}}
}

// messageMarker stands for a written message in TextEmailLayout: the
// frame is rendered first, then the message (escaped) goes in its place,
// so braces the shop typed are never read as variables.
const messageMarker = "\x00message\x00"

// TextEmailLayout is the built-in emails' frame around a message written
// as plain text (a workflow's own text, or one changed when sending): the
// shop's header and footer, no greeting of its own. Render it, then put
// the message in with WithMessage.
func TextEmailLayout() string {
	frame := emailLayout(layoutTexts{}, `<p style="margin:0 0 16px">`+messageMarker+"</p>\n")
	return strings.Replace(frame, `<p style="margin:0 0 12px"></p>`+"\n", "", 1)
}

// WithMessage puts message (HTML-escaped by escape) in a rendered
// TextEmailLayout, its blank lines as paragraphs and its lines as breaks.
func WithMessage(frame, message string, escape func(string) string) string {
	paras := strings.Split(strings.ReplaceAll(strings.TrimSpace(message), "\r\n", "\n"), "\n\n")
	for i, p := range paras {
		paras[i] = strings.ReplaceAll(escape(strings.TrimSpace(p)), "\n", "<br>")
	}
	html := strings.Join(paras, `</p>`+"\n"+`<p style="margin:0 0 16px">`)
	return strings.Replace(frame, messageMarker, html, 1)
}
