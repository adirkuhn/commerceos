package documents

import "strings"

// mailTexts are the words a quote or an order confirmation is emailed
// with by default, per language: {number}, {total}, {shop} and {name}
// are filled in. The screen's send form starts from the same words.
var mailTexts = map[string]map[string]string{
	"en": {
		"greeting": "Hello,", "greetingNamed": "Dear {name},", "closing": "Kind regards,\n{shop}",
		"quoteSubject": "Quote {number} from {shop}",
		"quoteBody":    "Please find attached our quote {number} for {total}. Let us know if you have any questions.",
		"orderSubject": "Order confirmation {number} from {shop}",
		"orderBody":    "Thank you for your order. Please find attached the confirmation of order {number} for {total}.",
	},
	"nl": {
		"greeting": "Hallo,", "greetingNamed": "Beste {name},", "closing": "Met vriendelijke groet,\n{shop}",
		"quoteSubject": "Offerte {number} van {shop}",
		"quoteBody":    "In de bijlage vind je onze offerte {number} van {total}. Laat het ons weten als je vragen hebt.",
		"orderSubject": "Orderbevestiging {number} van {shop}",
		"orderBody":    "Bedankt voor je bestelling. In de bijlage vind je de bevestiging van order {number} van {total}.",
	},
	"pt-BR": {
		"greeting": "Olá,", "greetingNamed": "Prezado(a) {name},", "closing": "Atenciosamente,\n{shop}",
		"quoteSubject": "Orçamento {number} de {shop}",
		"quoteBody":    "Segue em anexo nosso orçamento {number} de {total}. Fale conosco se tiver alguma dúvida.",
		"orderSubject": "Confirmação do pedido {number} de {shop}",
		"orderBody":    "Obrigado pelo seu pedido. Segue em anexo a confirmação do pedido {number} de {total}.",
	},
}

// DefaultEmail is the subject and message a quote or an order
// confirmation is emailed with unless the shop writes its own, in the
// document's language. Other kinds have their workflow's email.
func DefaultEmail(d Document) (subject, body string) {
	texts := mailTexts[language(d.Language)]
	kind := "quote"
	if d.Kind == KindOrder {
		kind = "order"
	}
	fill := strings.NewReplacer("{number}", d.Number, "{total}", Money(d.Gross, d.Currency, d.Language),
		"{shop}", d.Sender.Name, "{name}", d.Recipient.Name).Replace
	greeting := texts["greeting"]
	if strings.TrimSpace(d.Recipient.Name) != "" {
		greeting = texts["greetingNamed"]
	}
	return fill(texts[kind+"Subject"]), strings.Join([]string{fill(greeting), fill(texts[kind+"Body"]), fill(texts["closing"])}, "\n\n")
}
