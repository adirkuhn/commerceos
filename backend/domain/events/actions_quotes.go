package events

// Saved B2B quotes (backend/application/quotes).
var (
	QuoteCreated = defineAction("quotes.quote.created",
		"A B2B quote was saved for the first time, as a draft without a number. data: reference_text, line_count, total_minor_units, currency_code, customer_id.")
	QuoteFinalised = defineAction("quotes.quote.finalised",
		"A draft B2B quote was made final and took its number. data: number, reference, total_minor_units, currency_code.")
	QuoteUpdated = defineAction("quotes.quote.updated",
		"A saved B2B quote was saved over (changes: reference_text, quote_date, valid_until, prices_include_tax, customer_id, discount_basis_points, currency_code, layout_id, line_count, total_minor_units).")
	QuoteConverted = defineAction("quotes.quote.converted",
		"A sales order was created from a quote (it can happen more than once). data: sales_order_id, number, needs_stock_review.")
	QuoteDeleted = defineAction("quotes.quote.deleted",
		"A saved B2B quote was deleted. data: number, reference_text.")
	QuoteSent = defineAction("quotes.quote.sent",
		"A final B2B quote went to its customer: emailed with its PDF (now or as planned), or marked as sent by the shop (to whom is not recorded). data: number, method, planned.")
	QuoteSendScheduled = defineAction("quotes.quote.send_scheduled",
		"A final B2B quote's email was planned for later (to whom is not recorded). data: number.")
	QuoteSendCancelled = defineAction("quotes.quote.send_cancelled",
		"A planned email of a B2B quote was cancelled before it went out. data: number.")
)
