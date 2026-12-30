package events

// Message Center actions (backend/application/messagecenter).
var (
	MessageTemplateCreated = defineAction("messagecenter.message_template.created",
		"A message template was created. data: name, category, channels, text_language (the language of its own words), languages (every language it has words in).")
	MessageTemplateUpdated = defineAction("messagecenter.message_template.updated",
		"A message template changed (changes: name, category, channels, subject, body, text_body, has_design, text_language, languages, translations (subject/body/text per other language), enabled; reset_to_default when reset, translations_filled when the built-in words in the other languages were added to an unedited built-in template).")
	MessageTemplateDeleted = defineAction("messagecenter.message_template.deleted",
		"A message template was deleted. data: name.")
	AutomationRuleCreated = defineAction("messagecenter.automation_rule.created",
		"An automation rule (send a template when an event happens) was created. data: name, trigger_subject, template_id.")
	AutomationRuleUpdated = defineAction("messagecenter.automation_rule.updated",
		"An automation rule changed (changes: name, trigger_subject, conditions, template_id, channel_override, enabled).")
	AutomationRuleDeleted = defineAction("messagecenter.automation_rule.deleted",
		"An automation rule was deleted. data: name.")
	// The recipient address is never in these -- read the row by entity_id.
	SentEmailRecorded = defineAction("messagecenter.sent_email.recorded",
		"A message (email or WhatsApp) was saved in the sent-message history: as sending, just before it goes, or skipped by an automation rule. data: source, channel, status, trigger_subject.")
	SentEmailSent = defineAction("messagecenter.sent_email.sent",
		"A saved message was accepted by the mail server or WhatsApp connection. data: source, channel.")
	SentEmailFailed = defineAction("messagecenter.sent_email.failed",
		"A saved message could not be sent; it is not sent again by itself. data: source, channel.")
	SentEmailDeleted = defineAction("messagecenter.sent_email.deleted",
		"An entry was deleted from the sent-message history.")
	// entity_id is the customer.
	CustomerSentEmailsErased = defineAction("messagecenter.customer_sent_emails.erased",
		"The saved messages to a customer were erased (their personal data). data: deleted.")
	// entity_id is the tenant.
	SentEmailHistoryPurged = defineAction("messagecenter.sent_email_history.purged",
		"Saved messages older than the shop keeps them were deleted. data: deleted, keep_days.")
	SentEmailSettingsUpdated = defineAction("messagecenter.sent_email_settings.updated",
		"How long the shop keeps its sent messages changed (changes: keep_days).")
	SentEmailRead = defineAction("messagecenter.sent_email.read",
		"A read receipt said the recipient's mail app showed an email (disposition displayed); entity is the saved message or the document's send. data: source.")
	ReadReceiptSettingsUpdated = defineAction("messagecenter.read_receipt_settings.updated",
		"Whether the shop asks for read receipts, or where they go, changed (changes: ask, address).")
	TrackingSettingsUpdated = defineAction("messagecenter.tracking_settings.updated",
		"Whether the shop's WooCommerce orders get the parcel messages changed (#343; changes: woocommerce).")
	EmailLookUpdated = defineAction("messagecenter.email_look.updated",
		"The shop's look in its built-in customer emails changed (#387): its main colour or its logo. entity_id is the tenant id. changes: color (#rrggbb, empty = the built-in colour), logo_url (empty = no logo). No template is written.")
)
