package events

// Sales invoices (backend/application/invoices). Who is billed is personal
// data and never part of these events.
var (
	InvoiceCreated = defineAction("invoices.invoice.created",
		"A draft sales invoice or credit note was made. data: sales_order_id (empty when not from an order), customer_id, credits_invoice_id (empty unless a credit note), line_count.")
	InvoiceUpdated = defineAction("invoices.invoice.updated",
		"A draft sales invoice was saved (changes: customer_id, reference, currency, prices_include_tax, language, layout_id, payment_term_days, line_count).")
	InvoiceIssued = defineAction("invoices.invoice.issued",
		"A draft was issued: numbered, dated and fixed. data: number, gross_minor_units, currency.")
	InvoiceDeleted = defineAction("invoices.invoice.deleted",
		"A draft sales invoice was deleted.")
	InvoicePaymentRecorded = defineAction("invoices.payment.recorded",
		"A payment (negative for a refund) was recorded on an issued invoice; entity_id is the payment. data: invoice_id, amount_minor_units, currency, paid_on, balance_minor_units (left to pay after it).")
	InvoicePaymentDeleted = defineAction("invoices.payment.deleted",
		"A payment recorded by mistake was removed; entity_id is the payment. data: invoice_id, amount_minor_units, balance_minor_units (left to pay after it).")
	InvoiceSent = defineAction("invoices.invoice.sent",
		"An issued invoice or credit note was emailed with its PDF (to whom is not recorded). data: number.")
)

// InvoiceLayoutChanged: the layout an invoice prints in, which may change
// after it is issued (it changes nothing but its look).
var InvoiceLayoutChanged = defineAction("invoices.invoice.layout_changed",
	"The layout an invoice or credit note prints in was changed (changes: layout_id).")
