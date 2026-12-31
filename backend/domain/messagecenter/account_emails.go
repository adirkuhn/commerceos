package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// Account emails (#409 phase 3) are the emails about a customer's account
// with the shop: the shop's sign-in link, the newsletter's confirmation,
// a new email address's confirmation link and the notice to the old one,
// and the WhatsApp confirmation link. Like the document emails no rule
// sends them: the shop's site and the customer pages do, each with its own
// link and how long it works.
const (
	DefaultSignInLink             = "sign_in_link"
	DefaultNewsletterConfirmation = "newsletter_confirmation"
	DefaultEmailChangeConfirm     = "email_change_confirm"
	DefaultEmailChangedNotice     = "email_changed_notice"
	DefaultWhatsAppLink           = "whatsapp_link"
)

const (
	TriggerSignInLink             = "storefront.customer.email_sign_in"
	TriggerNewsletterConfirmation = "newsletter.subscriber.email_confirmation"
	TriggerEmailChangeConfirm     = "customers.email_change.email_confirm"
	TriggerEmailChangedNotice     = "customers.email_change.email_changed"
	TriggerWhatsAppLink           = "customers.channel_contact.email_whatsapp_link"
)

// SentWithStorefront and SentWithCustomers mark the templates the shop's
// site and the customer pages send themselves.
const (
	SentWithStorefront = "storefront"
	SentWithCustomers  = "customers"
)

// CategoryAccount is the account emails' category.
const CategoryAccount Category = "account"

var accountEmails = []documentEmail{
	{DefaultSignInLink, TriggerSignInLink, SentWithStorefront, CategoryAccount},
	{DefaultNewsletterConfirmation, TriggerNewsletterConfirmation, SentWithStorefront, CategoryAccount},
	{DefaultEmailChangeConfirm, TriggerEmailChangeConfirm, SentWithCustomers, CategoryAccount},
	{DefaultEmailChangedNotice, TriggerEmailChangedNotice, SentWithCustomers, CategoryAccount},
	{DefaultWhatsAppLink, TriggerWhatsAppLink, SentWithCustomers, CategoryAccount},
}

var accountTriggers = []Trigger{
	{Subject: TriggerSignInLink, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithStorefront, EventVariables: []Variable{
		text("customer_first_name", "Ana"), text("link", "https://shop.example/account/sign-in?token=abc123"), text("minutes", 15),
	}},
	{Subject: TriggerNewsletterConfirmation, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithStorefront, EventVariables: []Variable{
		text("confirm_link", "https://shop.example/newsletter/confirm?token=abc123"),
		text("unsubscribe_link", "https://shop.example/newsletter/unsubscribe?token=def456"), text("days", 7),
	}},
	{Subject: TriggerEmailChangeConfirm, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithCustomers, EventVariables: []Variable{
		text("customer_first_name", "Ana"), text("new_email", "ana.new@example.com"), text("link", "https://shop.example/e/abc123"), text("hours", 48),
	}},
	{Subject: TriggerEmailChangedNotice, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithCustomers, EventVariables: []Variable{
		text("customer_first_name", "Ana"), text("new_email", "ana.new@example.com"),
	}},
	{Subject: TriggerWhatsAppLink, Audience: Audience{Kind: AudienceCustomer}, SentWith: SentWithCustomers, EventVariables: []Variable{
		text("customer_first_name", "Ana"), text("link", "https://shop.example/w/abc123"), text("hours", 24),
	}},
}

// accountText is an account email's words in one language: the button
// (to the link variable named by its entry) and what comes after it.
type accountText struct {
	name, description, subject, heading, intro, button, after string
	// unsubscribe labels the newsletter's small unsubscribe link.
	unsubscribe string
}

// accountButtons: the variable each account email's button goes to; ""
// for none.
var accountButtons = map[string]string{
	DefaultSignInLink: "link", DefaultNewsletterConfirmation: "confirm_link",
	DefaultEmailChangeConfirm: "link", DefaultWhatsAppLink: "link",
}

// accountLocale: a language's account emails; hello greets someone the
// shop has no name of (a newsletter subscriber).
type accountLocale struct {
	greeting, hello string
	texts           map[string]accountText
}

// unnamed: the account emails sent to someone the shop has no name of.
var unnamed = map[string]bool{DefaultNewsletterConfirmation: true}

var accountTextsByLocale = map[locale.Locale]accountLocale{
	locale.English: {greeting: firstNameGreeting("Hi"), hello: "Hi,", texts: map[string]accountText{
		DefaultSignInLink: {
			name: "Sign-in link", description: "Sent when a shopper asks to sign in on the shop's site: a link that signs them in once.",
			subject: "Your sign-in link for {{store_name}}", heading: "Sign in to {{store_name}}",
			intro:  "Click the button below to sign in. The link expires in {{minutes}} minutes and can only be used once.",
			button: "Sign in", after: "If you didn't ask for this, ignore this email.",
		},
		DefaultNewsletterConfirmation: {
			name: "Newsletter confirmation", description: "Sent when someone subscribes to the newsletter on the shop's site: they are subscribed once they confirm.",
			subject: "Confirm your subscription to {{store_name}}", heading: "Confirm your subscription",
			intro:  "Please confirm you'd like to receive emails from {{store_name}}.",
			button: "Yes, subscribe me", after: "If you didn't sign up, ignore this email -- you won't be subscribed. The link works for {{days}} days.",
			unsubscribe: "Unsubscribe",
		},
		DefaultEmailChangeConfirm: {
			name: "New email address: confirm", description: "Sent to a customer's new email address when they ask to change it: they confirm it, then the shop approves the change.",
			subject: "Confirm your new email address", heading: "Confirm your new email address",
			intro:  "It was asked to make {{new_email}} your email with us. To confirm, click the button below (valid for {{hours}} hours).",
			button: "Confirm my email", after: "The shop then approves the change. If you did not ask for this, ignore this email: nothing changes.",
		},
		DefaultEmailChangedNotice: {
			name: "Email address changed", description: "Sent to a customer's old email address once the shop approved the change.",
			subject: "Your email address was changed", heading: "Your email address was changed",
			intro: "Your email with us is now {{new_email}}. Next messages go there.",
			after: "If you did not ask for this, reply to this email or contact the shop.",
		},
		DefaultWhatsAppLink: {
			name: "WhatsApp confirmation link", description: "Sent when a customer asks the shop's site to send shipment updates on WhatsApp: the link confirms their number.",
			subject: "Confirm your WhatsApp", heading: "Confirm your WhatsApp",
			intro:  "To get shipment updates on WhatsApp, open this link on your phone and send the message that appears (valid for {{hours}} hours).",
			button: "Confirm on WhatsApp", after: "If you did not ask for this, ignore this email.",
		},
	}},
	locale.Dutch: {greeting: firstNameGreeting("Hoi"), hello: "Hoi,", texts: map[string]accountText{
		DefaultSignInLink: {
			name: "Inloglink", description: "Verstuurd als een klant op de website van de winkel wil inloggen: een link die één keer inlogt.",
			subject: "Je inloglink voor {{store_name}}", heading: "Inloggen bij {{store_name}}",
			intro:  "Klik op de knop hieronder om in te loggen. De link verloopt na {{minutes}} minuten en werkt maar één keer.",
			button: "Inloggen", after: "Heb je hier niet om gevraagd, negeer deze e-mail dan.",
		},
		DefaultNewsletterConfirmation: {
			name: "Nieuwsbrief bevestigen", description: "Verstuurd als iemand zich op de website van de winkel aanmeldt voor de nieuwsbrief: na de bevestiging is de aanmelding rond.",
			subject: "Bevestig je inschrijving bij {{store_name}}", heading: "Bevestig je inschrijving",
			intro:  "Bevestig dat je e-mails van {{store_name}} wilt ontvangen.",
			button: "Ja, schrijf me in", after: "Heb je je niet aangemeld? Negeer dan deze e-mail -- je wordt niet ingeschreven. De link werkt {{days}} dagen.",
			unsubscribe: "Uitschrijven",
		},
		DefaultEmailChangeConfirm: {
			name: "Nieuw e-mailadres: bevestigen", description: "Verstuurd naar het nieuwe e-mailadres van een klant die het wil wijzigen: de klant bevestigt het, daarna keurt de winkel de wijziging goed.",
			subject: "Bevestig je nieuwe e-mailadres", heading: "Bevestig je nieuwe e-mailadres",
			intro:  "Er is gevraagd om {{new_email}} je e-mailadres bij ons te maken. Klik op de knop hieronder om het te bevestigen ({{hours}} uur geldig).",
			button: "E-mailadres bevestigen", after: "Daarna keurt de winkel de wijziging goed. Heb je hier niet om gevraagd, negeer deze e-mail dan: er verandert niets.",
		},
		DefaultEmailChangedNotice: {
			name: "E-mailadres gewijzigd", description: "Verstuurd naar het oude e-mailadres van een klant zodra de winkel de wijziging heeft goedgekeurd.",
			subject: "Je e-mailadres is gewijzigd", heading: "Je e-mailadres is gewijzigd",
			intro: "Je e-mailadres bij ons is nu {{new_email}}. Volgende berichten gaan daarheen.",
			after: "Heb je hier niet om gevraagd, antwoord dan op deze e-mail of neem contact op met de winkel.",
		},
		DefaultWhatsAppLink: {
			name: "WhatsApp-bevestigingslink", description: "Verstuurd als een klant via de website van de winkel zendingsupdates op WhatsApp wil: de link bevestigt het nummer.",
			subject: "Bevestig je WhatsApp", heading: "Bevestig je WhatsApp",
			intro:  "Wil je updates over je zending via WhatsApp? Open deze link op je telefoon en verstuur het bericht dat verschijnt ({{hours}} uur geldig).",
			button: "Bevestigen op WhatsApp", after: "Heb je hier niet om gevraagd, negeer deze e-mail dan.",
		},
	}},
	locale.Portuguese: {greeting: firstNameGreeting("Olá"), hello: "Olá,", texts: map[string]accountText{
		DefaultSignInLink: {
			name: "Link de acesso", description: "Enviado quando um cliente pede para entrar no site da loja: um link que entra uma única vez.",
			subject: "Seu link de acesso a {{store_name}}", heading: "Entrar em {{store_name}}",
			intro:  "Clique no botão abaixo para entrar. O link expira em {{minutes}} minutos e só pode ser usado uma vez.",
			button: "Entrar", after: "Se não foi você que pediu, ignore este e-mail.",
		},
		DefaultNewsletterConfirmation: {
			name: "Confirmação da newsletter", description: "Enviado quando alguém assina a newsletter no site da loja: a assinatura vale depois da confirmação.",
			subject: "Confirme sua inscrição em {{store_name}}", heading: "Confirme sua inscrição",
			intro:  "Confirme que você quer receber e-mails de {{store_name}}.",
			button: "Sim, quero me inscrever", after: "Se você não se inscreveu, ignore este e-mail -- você não será inscrito. O link vale por {{days}} dias.",
			unsubscribe: "Cancelar inscrição",
		},
		DefaultEmailChangeConfirm: {
			name: "Novo e-mail: confirmar", description: "Enviado ao novo e-mail de um cliente que pediu para trocá-lo: o cliente confirma, depois a loja aprova a troca.",
			subject: "Confirme seu novo e-mail", heading: "Confirme seu novo e-mail",
			intro:  "Foi pedido que {{new_email}} passe a ser o seu e-mail conosco. Para confirmar, clique no botão abaixo (vale {{hours}} horas).",
			button: "Confirmar meu e-mail", after: "Depois, a loja aprova a troca. Se não foi você que pediu, ignore este e-mail: nada muda.",
		},
		DefaultEmailChangedNotice: {
			name: "E-mail alterado", description: "Enviado ao e-mail antigo de um cliente quando a loja aprova a troca.",
			subject: "Seu e-mail foi alterado", heading: "Seu e-mail foi alterado",
			intro: "Seu e-mail conosco agora é {{new_email}}. As próximas mensagens vão para lá.",
			after: "Se não foi você que pediu, responda a este e-mail ou fale com a loja.",
		},
		DefaultWhatsAppLink: {
			name: "Link de confirmação do WhatsApp", description: "Enviado quando um cliente pede no site da loja para receber as atualizações do envio pelo WhatsApp: o link confirma o número.",
			subject: "Confirme seu WhatsApp", heading: "Confirme seu WhatsApp",
			intro:  "Para receber as atualizações do envio pelo WhatsApp, abra este link no celular e envie a mensagem que aparecer (vale {{hours}} horas).",
			button: "Confirmar no WhatsApp", after: "Se não foi você que pediu, ignore este e-mail.",
		},
	}},
}

// accountContent is an account email's HTML content and its plain text.
func accountContent(greeting, key string, t accountText) (content, plain string) {
	content = heading(t.heading) + paragraph(t.intro)
	plain = greeting + "\n\n" + t.intro
	if v := accountButtons[key]; v != "" {
		content += buttonFor(v, t.button)
		plain += "\n\n{{" + v + "}}"
	}
	if t.after != "" {
		content += paragraph(t.after)
		plain += "\n\n" + t.after
	}
	if t.unsubscribe != "" {
		content += `<p style="margin:0;font-size:12px;color:#6b7280"><a href="{{unsubscribe_link}}" style="color:#6b7280">` + t.unsubscribe + "</a></p>\n"
		plain += "\n\n" + t.unsubscribe + ": {{unsubscribe_link}}"
	}
	return content, plain + "\n\n{{store_name}}"
}

// accountDefaults is every account email in lang, in the shop's layout.
func accountDefaults(lang locale.Locale, layout layoutTexts) []DefaultTemplate {
	texts, ok := accountTextsByLocale[lang]
	if !ok {
		texts = accountTextsByLocale[locale.English]
	}
	out := make([]DefaultTemplate, 0, len(accountEmails))
	for _, e := range accountEmails {
		t := texts.texts[e.key]
		layout.greeting = texts.greeting
		if unnamed[e.key] {
			layout.greeting = texts.hello
		}
		content, plain := accountContent(layout.greeting, e.key, t)
		out = append(out, selfSentDefault(e, t.name, t.description, t.subject, emailLayout(layout, content), plain))
	}
	return out
}
