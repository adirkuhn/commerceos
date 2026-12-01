package events

// Document layouts (backend/application/layouts).
var (
	LayoutCreated = defineAction("settings.document_layout.created",
		"A type of document was given its own layout. data: kind (quote, order or invoice), style.")
	LayoutUpdated = defineAction("settings.document_layout.updated",
		"A document layout was changed (changes: style, accent_color, font, logo_side, address_side, footer, has_logo, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text, show_payment_qr).")
	LayoutDeleted = defineAction("settings.document_layout.deleted",
		"A type of document's layout was reset; it prints in the standard layout again. data: kind.")
)
