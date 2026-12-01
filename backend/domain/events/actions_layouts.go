package events

// Document layouts (backend/application/layouts).
var (
	LayoutCreated = defineAction("settings.document_layout.created",
		"A document layout was added. data: name, style, default_for (the types it is the default for, comma-separated).")
	LayoutUpdated = defineAction("settings.document_layout.updated",
		"A document layout was changed (changes: name, style, accent_color, font, logo_side, address_side, footer, has_logo, logo_size, text_size, hidden_details, hidden_facts, hide_payment_text, show_payment_qr).")
	LayoutDeleted = defineAction("settings.document_layout.deleted",
		"A document layout was deleted; its documents print in their type's default. data: name.")
	LayoutDefaultsChanged = defineAction("settings.document_layout.defaults_changed",
		"The document types a layout is the default for changed (changes: default_for).")
)
