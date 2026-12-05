package events

// Custom fields (backend/application/customfields). Values can hold
// personal data and stay out of events: only ids, the kind of record and
// the field type.
var (
	CustomFieldCreated = defineAction("settings.custom_field.created",
		"A custom field was added to a kind of record. data: entity, type, required, show_on_pdf.")
	CustomFieldUpdated = defineAction("settings.custom_field.updated",
		"A custom field's labels, type, options or flags were changed. data: entity, type, required, show_on_pdf.")
	CustomFieldArchived = defineAction("settings.custom_field.archived",
		"A custom field was archived: forms and PDFs leave it out; values stay. data: entity.")
	CustomFieldRestored = defineAction("settings.custom_field.restored",
		"An archived custom field was brought back. data: entity.")
	CustomFieldsReordered = defineAction("settings.custom_fields.reordered",
		"The custom fields of a kind of record were put in a new order. data: entity, count.")
	CustomFieldValuesChanged = defineAction("settings.custom_field_values.changed",
		"A record's custom field values were changed. The entity id is the record; data: entity, definition_ids (never the values).")
)
