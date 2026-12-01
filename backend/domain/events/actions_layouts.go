package events

// Document layouts (backend/application/layouts).
var (
	LayoutCreated = defineAction("settings.document_layout.created",
		"A document layout was added for a type of document. data: kind (quote, order or invoice), name, style, is_default.")
	LayoutUpdated = defineAction("settings.document_layout.updated",
		"A document layout was changed (changes: name, style, accent_color, font, logo_side, address_side, footer, has_logo, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text, show_payment_qr).")
	LayoutDeleted = defineAction("settings.document_layout.deleted",
		"A document layout was deleted; its documents print in their type's default (or the standard layout when it was the last). data: kind, name.")
	LayoutMadeDefault = defineAction("settings.document_layout.made_default",
		"A document layout became the default for its type of document. data: kind.")
)
