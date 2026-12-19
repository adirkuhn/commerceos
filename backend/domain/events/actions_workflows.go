package events

// Invoice workflows (backend/application/workflows).
var (
	WorkflowCreated = defineAction("settings.invoice_workflow.created",
		"An invoice workflow was added. data: name, payment_term_days, number_format, is_default, reminders_on.")
	WorkflowUpdated = defineAction("settings.invoice_workflow.updated",
		"An invoice workflow was changed (changes: name, payment_term_days, number_format, payment_text_languages, reminders_on, reminder_first_days, reminder_repeat_days, reminder_max, reminder_subject_languages, reminder_text_languages, email_subject_languages, email_text_languages, sender_identity_id).")
	WorkflowDeleted = defineAction("settings.invoice_workflow.deleted",
		"An invoice workflow was deleted; what followed it follows the default workflow. data: name.")
	WorkflowDefaultChanged = defineAction("settings.invoice_workflow.default_changed",
		"Another invoice workflow became the shop's default. data: previous_id.")
)

// Order -> invoice rules (backend/application/workflows order_rules.go and
// application/orderrules). The order's customer is personal data and never
// part of these events.
var (
	OrderRuleCreated = defineAction("settings.order_invoice_rule.created",
		"An order -> invoice rule was added to a workflow. data: workflow_id, name, enabled, sources, payment_method_count, trigger_status, action, send_email, settle.")
	OrderRuleUpdated = defineAction("settings.order_invoice_rule.updated",
		"An order -> invoice rule was changed, turned on or off (changes: name, enabled, sources, payment_method_count, trigger_status, action, send_email, settle, active_from). data: reason email_needs_settle when the system turned settle on for a rule that emails (#205); absent on an edit.")
	OrderRuleDeleted = defineAction("settings.order_invoice_rule.deleted",
		"An order -> invoice rule was deleted. data: name.")
	OrderRuleApplied = defineAction("invoices.order_rule.applied",
		"A rule made an order's invoice; entity_id is the order. data: rule_id, invoice_id, action (draft, issue), paid (its payment was recorded), emailed.")
	OrderRuleFailed = defineAction("invoices.order_rule.failed",
		"A rule could not finish an order's invoice; the shop was told. entity_id is the order. data: rule_id, invoice_id (empty when none was made), step (create, issue, payment, email), code.")
	OrderRuleHeld = defineAction("invoices.order_rule.held",
		"A rule that issues kept an order's invoice as a draft: a line charges an amount at 0% VAT or without a VAT code, or (reason email_needs_settle) the rule emails without recording the payment and the order is paid. The shop was told. entity_id is the order. data: rule_id, invoice_id, lines (how many 0% lines), reason (only email_needs_settle; absent for 0% lines).")
	OrderRuleSettingsUpdated = defineAction("settings.order_rule_settings.updated",
		"The shop's settings for every order rule were saved; entity_id is the tenant (changes: walk_in_name).")
)
