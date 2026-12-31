package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// The staff notification email (#409 phase 3) is the frame every
// notification goes to the team in: its title and message, written per
// kind in domain/notifications, and a button to open it in the admin. The
// notifications send it to their recipients; no rule does.
const (
	DefaultStaffNotification = "staff_notification"
	TriggerStaffNotification = "notifications.notification.email"
	// SentWithNotifications marks a template the notifications send.
	SentWithNotifications = "notifications"
	// CategoryStaff is the emails to the shop's own team's category.
	CategoryStaff Category = "staff"
)

var staffNotificationEmails = []documentEmail{
	{DefaultStaffNotification, TriggerStaffNotification, SentWithNotifications, CategoryStaff},
}

// Who gets a notification is chosen per kind in the notification
// settings, so the trigger names no staff category.
var staffNotificationTriggers = []Trigger{
	{Subject: TriggerStaffNotification, Audience: Audience{Kind: AudienceStaff}, SentWith: SentWithNotifications, EventVariables: []Variable{
		text("title", "Import completed"), text("message", "Imported 120 products (4 already linked, 2 skipped)"),
		text("link", "https://admin.example.com/sync-log"),
	}},
}

// staffNotificationText is the frame's words in one language.
type staffNotificationText struct {
	name, description, open, footer string
}

var staffNotificationTexts = map[locale.Locale]staffNotificationText{
	locale.English: {
		name: "Team notification", description: "Every notification emailed to your team: its title, message and a link to it.",
		open:   "Open in CommerceOS",
		footer: "You get this because of your notification settings in CommerceOS (Settings, Notifications).",
	},
	locale.Dutch: {
		name: "Teammelding", description: "Elke melding die je team per e-mail krijgt: de titel, het bericht en een link ernaar.",
		open:   "Openen in CommerceOS",
		footer: "Je ontvangt dit vanwege je meldingsinstellingen in CommerceOS (Instellingen, Meldingen).",
	},
	locale.Portuguese: {
		name: "Notificação da equipe", description: "Cada notificação enviada por e-mail à sua equipe: o título, a mensagem e um link para ela.",
		open:   "Abrir no CommerceOS",
		footer: "Você recebe isto por causa das suas configurações de notificação no CommerceOS (Configurações, Notificações).",
	},
}

const staffSubject = "CommerceOS: {{title}}"

// staffNotificationContent is the email's HTML content and its plain text.
func staffNotificationContent(t staffNotificationText) (content, plain string) {
	content = "{{#message}}" + paragraph("{{message}}") + "{{/message}}" + buttonFor("link", t.open) +
		`<p style="margin:0;font-size:12px;color:#6b7280">` + t.footer + "</p>\n"
	plain = "{{title}}{{#message}}\n\n{{message}}{{/message}}{{#link}}\n\n" + t.open + ": {{link}}{{/link}}\n\n" + t.footer
	return content, plain
}

// staffNotificationDefaults is the staff notification email in lang.
func staffNotificationDefaults(lang locale.Locale, layout layoutTexts) []DefaultTemplate {
	t, ok := staffNotificationTexts[lang]
	if !ok {
		t = staffNotificationTexts[locale.English]
	}
	// The title stands where a customer email greets.
	layout.greeting = "<strong>{{title}}</strong>"
	content, plain := staffNotificationContent(t)
	e := staffNotificationEmails[0]
	return []DefaultTemplate{selfSentDefault(e, t.name, t.description, staffSubject, emailLayout(layout, content), plain)}
}
