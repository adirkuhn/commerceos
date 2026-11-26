package events

// Sales invoices (backend/application/invoices). Who is billed is personal
// data and never part of these events.
var (
	InvoiceCreated = defineAction("invoices.invoice.created",
		"A draft sales invoice was made. data: sales_order_id (empty when not from an order), customer_id, line_count.")
	InvoiceUpdated = defineAction("invoices.invoice.updated",
		"A draft sales invoice was saved (changes: customer_id, reference, currency, prices_include_tax, language, payment_term_days, line_count).")
	InvoiceIssued = defineAction("invoices.invoice.issued",
		"A draft was issued: numbered, dated and fixed. data: number, gross_minor_units, currency.")
	InvoiceDeleted = defineAction("invoices.invoice.deleted",
		"A draft sales invoice was deleted.")
)
