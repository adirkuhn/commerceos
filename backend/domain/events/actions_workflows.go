package events

// Invoice workflows (backend/application/workflows).
var (
	WorkflowCreated = defineAction("settings.invoice_workflow.created",
		"An invoice workflow was added. data: name, payment_term_days, number_format, is_default, reminders_on.")
	WorkflowUpdated = defineAction("settings.invoice_workflow.updated",
		"An invoice workflow was changed (changes: name, payment_term_days, number_format, payment_text_languages, reminders_on, reminder_first_days, reminder_repeat_days, reminder_max, reminder_subject_languages, reminder_text_languages, email_subject_languages, email_text_languages).")
	WorkflowDeleted = defineAction("settings.invoice_workflow.deleted",
		"An invoice workflow was deleted; what followed it follows the default workflow. data: name.")
	WorkflowDefaultChanged = defineAction("settings.invoice_workflow.default_changed",
		"Another invoice workflow became the shop's default. data: previous_id.")
)
