package events

// Sales invoices (backend/application/invoices). Who is billed is personal
// data and never part of these events.
var (
	InvoiceCreated = defineAction("invoices.invoice.created",
		"A draft sales invoice or credit note was made. data: sales_order_id (empty when not from an order), customer_id, credits_invoice_id (empty unless a credit note), line_count.")
	InvoiceUpdated = defineAction("invoices.invoice.updated",
		"A draft sales invoice was saved (changes: customer_id, reference, currency, prices_include_tax, language, layout_id, payment_term_days, line_count, sender_identity_id).")
	InvoiceRefundApplied = defineAction("invoices.invoice.refund_applied",
		"A refund of a sales order was recorded while the order's invoice was a draft not edited by hand: its lines were made from the order again, net of the order's refunds (#295). data: sales_order_id, refund_id (changes: line_count, gross_minor_units).")
	InvoiceOrderLinesApplied = defineAction("invoices.invoice.order_lines_applied",
		"A line was added to a sales order while its invoice was a draft not edited by hand (an item added while picking or packing, #335): its lines were made from the order again, net of the order's refunds. data: sales_order_id, line_item_id (changes: line_count, gross_minor_units).")
	InvoiceRefundReviewFlagged = defineAction("invoices.invoice.refund_review_flagged",
		"A refund of a sales order was recorded while the order's invoice was a draft edited by hand (or reopened): its lines stay as typed and it is marked for the shop to check them (changes: refund_review). data: sales_order_id, refund_id.")
	InvoiceRefundCredited = defineAction("invoices.invoice.refund_credited",
		"A refund of a sales order recorded after the order's invoice was issued was put on a draft credit note of that invoice, for the shop to check and issue (#295): a credit note made for it (created true; invoices.invoice.created too), or the lines of the refund added to the draft credit note made for an earlier refund of the same invoice. entity_id is the credit note. data: refund_id, sales_order_id, invoice_id, created, by_hand (changes: line_count, gross_minor_units).")
	InvoiceAddedLinesCredited = defineAction("invoices.invoice.added_lines_credited",
		"Items added to a sales order after its invoice was issued (packing finished after the carrier scan, #337) were put as positive lines on the draft credit note made for the order's refunds, which stays a credit with them: they came off the refund. entity_id is the credit note. data: sales_order_id, invoice_id, line_item_ids (changes: line_count, gross_minor_units).")
	InvoiceLinesNotInvoiced = defineAction("invoices.invoice.lines_not_invoiced",
		"Items added to a sales order after its invoice was issued (#337) could not go on a document by themselves -- no draft credit note of the order's refunds, one typed by hand, or one they would bring to zero or more -- and are to be invoiced by the shop, who is notified. entity_id is the issued invoice. data: sales_order_id, order_number, line_item_ids, items (their names), gross_minor_units, currency, reason (no_credit_note, credit_note_edited, exceeds_credit, credit_note_deleted).")
	InvoiceIssued = defineAction("invoices.invoice.issued",
		"A draft was issued: numbered, dated and fixed. data: number, gross_minor_units, currency.")
	InvoiceReopened = defineAction("invoices.invoice.reopened",
		"An issued invoice nobody had seen yet (never sent, unpaid, not credited, not from an order or recorded from elsewhere, dated in an open period) was taken back to a draft to be fixed. It keeps its number and issue date: issuing it again reuses the number, works its due date out again and picks its payment text again. Its journal entry is reversed until then. data: number (changes: status, due_date, payment_text).")
	InvoiceDeleted = defineAction("invoices.invoice.deleted",
		"A draft sales invoice was deleted, or merged into another (invoices.invoice.merged; data: merged_into).")
	InvoiceOriginalMadePrivate = defineAction("invoices.invoice.original_made_private",
		"An external invoice's original file, saved before private storage existed, was moved into private storage by cmd/move-private-files: the file is read only through the API from now on; its bytes are unchanged.")
	InvoicePaymentRecorded = defineAction("invoices.payment.recorded",
		"A payment (negative for a refund) was recorded on an issued invoice; entity_id is the payment. data: invoice_id, amount_minor_units, currency, paid_on, balance_minor_units (left to pay after it).")
	InvoicePaymentDeleted = defineAction("invoices.payment.deleted",
		"A payment recorded by mistake was removed; entity_id is the payment. data: invoice_id, amount_minor_units, balance_minor_units (left to pay after it); bank_transaction_id when it was paid from the bank.")
	InvoicePaymentBooked = defineAction("invoices.payment.booked",
		"A payment that waited for its bank transaction was matched with one, or booked on the account it was paid from (a loan, a write-off); entity_id is the payment. data: invoice_id; bank_transaction_id or ledger_account_id.")
	InvoicePaymentAccountChanged = defineAction("invoices.payment.account_changed",
		"A booked payment was moved to another money account (#325, in bulk, owners and admins): its journal entry is reversed and posted again on the new account, on the first open day when its date is in a filed VAT period or closed year. Amount, invoice, revenue and VAT do not change. entity_id is the payment. data: invoice_id, from_account_id, to_account_id (financial accounts) (changes: ledger_account_id).")
	InvoiceSent = defineAction("invoices.invoice.sent",
		"An issued invoice or credit note was sent: emailed with its PDF (to whom is not recorded), or marked as sent by the shop. data: number, method (email, manual), attach_ubl, planned (it waited for its time).")
	InvoiceSendScheduled = defineAction("invoices.invoice.send_scheduled",
		"An invoice's email was planned for later (to whom is not recorded). data: number, attach_ubl.")
	InvoiceSendFailed = defineAction("invoices.invoice.send_failed",
		"An invoice's email could not go out; why is kept with the send and shown in the Message Center's Sent list (to whom and the mail server's words are not recorded here). data: number, planned (it waited for its time).")
	InvoiceSendCancelled = defineAction("invoices.invoice.send_cancelled",
		"A planned email of an invoice was cancelled before it went out. data: number.")
	InvoiceReminderSent = defineAction("invoices.reminder.sent",
		"A payment reminder for an overdue invoice was emailed with its PDF (to whom is not recorded). data: invoice_number, reminder (1 for the first), manual (sent by hand, not by its workflow's schedule).")
)

// InvoiceExchangeRateSet: a rate typed in (or cleared) on a draft in
// another currency than the shop's.
var InvoiceExchangeRateSet = defineAction("invoices.invoice.exchange_rate_set",
	"An exchange rate was typed in on a draft invoice in another currency than the shop's, or cleared to take the rate of its issue date. data: currency, typed_in.")

// InvoiceLayoutChanged: the layout an invoice prints in, which may change
// after it is issued (it changes nothing but its look).
var InvoiceLayoutChanged = defineAction("invoices.invoice.layout_changed",
	"The layout an invoice or credit note prints in was changed (changes: layout_id).")

// InvoicePaymentTextChanged: an issued invoice's kept payment text was
// switched, as when the payment of an invoice issued with the paid text is
// deleted and it asks to be paid again, or a payment settles it in full
// and it says it was paid.
var InvoicePaymentTextChanged = defineAction("invoices.invoice.payment_text_changed",
	"An issued invoice's payment text was switched: deleting the payment of an invoice issued with the paid text gives it the text asking to be paid again, so its PDF no longer says it was paid; a payment that settles it in full gives it the paid text (changes: says_paid).")

// InvoiceWorkflowChanged: an issued invoice moved to another workflow,
// which decides its emails and reminders from then on.
var InvoiceWorkflowChanged = defineAction("invoices.invoice.workflow_changed",
	"An issued invoice or credit note was moved to another workflow: its emails, reminders and sender identity follow that one from now on; its number, dates and payment text stay as issued (changes: workflow_id, sender_identity_id; payment_text_kept when an invoice issued before payment texts were kept with it now keeps the one it showed).")

// Recurring invoices (application/invoices/recurring.go). Who is billed is
// personal data and never part of these events.
var (
	RecurringInvoiceCreated = defineAction("invoices.recurring_invoice.created",
		"A recurring invoice was set up. data: customer_id, every, unit, start_date, auto_send.")
	RecurringInvoiceUpdated = defineAction("invoices.recurring_invoice.updated",
		"A recurring invoice was changed, paused or resumed (changes: customer_id, every, unit, next_date, auto_send, line_count, active).")
	RecurringInvoiceDeleted = defineAction("invoices.recurring_invoice.deleted",
		"A recurring invoice was stopped for good; the invoices it made stay.")
)

// External invoices (application/invoices/external.go): made outside the
// shop and recorded here. Who is billed is personal data and never part of
// these events; nor is the original's name.
var (
	InvoiceExternalRecorded = defineAction("invoices.external_invoice.recorded",
		"An invoice made elsewhere was recorded (issued at once). data: number, gross_minor_units, currency, has_file.")
	InvoiceExternalUpdated = defineAction("invoices.external_invoice.updated",
		"An external invoice was changed before any payment (changes: number, issue_date, due_date, currency, line_count, has_file).")
	InvoiceExternalDeleted = defineAction("invoices.external_invoice.deleted",
		"An external invoice was deleted before any payment, with its original, or merged into another (invoices.invoice.merged; data: merged_into).")
	InvoiceExternalOrderLinked = defineAction("invoices.external_invoice.order_linked",
		"An external invoice was found to be an order's invoice (its reference names the order) and linked to it, so the order is not invoiced twice. data: sales_order_id.")
)

// Invoices stored twice (application/invoices/dedupe.go): from two
// sources, or made twice.
var (
	InvoiceMerged = defineAction("invoices.invoice.merged",
		"Two invoices that were one stored twice were merged by the shop: the other one (a draft, or an invoice recorded from elsewhere; one issued here is never removed) had its payments, bank match proposals, order and recurring invoice links, import links, source ids, custom field values and original moved onto this one, a draft kept filled its empty fields from it, and it was deleted (invoices.invoice.deleted or invoices.external_invoice.deleted); the entries of both, of the payments moved and of their bank transactions are posted again. entity_id is the invoice kept (data: merged_id, payments, repost: the documents posted again as type:id).")
	InvoiceSourceLinked = defineAction("invoices.invoice.source_linked",
		"A source delivered an invoice already stored (the same number with the same total from an import); it was linked to the stored one instead of being stored twice. entity_id is the invoice (data: source).")
)

// Payments recorded twice (application/paydedupe): by two sources, or by
// a source and a bank match.
var (
	InvoicePaymentMerged = defineAction("invoices.payment.merged",
		"The shop found a payment recorded twice on an invoice and removed the second (invoices.payment.deleted, data: merged_into); its source ids moved onto this one. entity_id is the payment kept (data: invoice_id, merged_id).")
	InvoicePaymentSourceLinked = defineAction("invoices.payment.source_linked",
		"A source (an import, an order rule) delivered a payment the invoice has already (the same amount, dated at most two days apart); it was linked to the stored one instead of being recorded twice. entity_id is the payment (data: invoice_id, source).")
)

// The repair of invoices made from an order whose total was not the
// order's (issue #116; application/invoices.RepairOrderTotals).
var (
	InvoiceCorrected = defineAction("invoices.invoice.corrected",
		"An issued invoice made from a sales order, never sent and in an open period, came to another total than its order (VAT worked out again instead of copied), or put a line under another VAT code than its order line's: its lines took the order lines' amounts and codes as charged and its entry is posted again. data: sales_order_id, reason (total or vat_code), gross_before_minor_units, gross_minor_units, vat_before_minor_units, vat_minor_units, vat_codes_before, vat_codes (each line's VAT code id).")
	// #301: an invoice the bookkeeping import brought in, corrected to
	// the amounts its bookkeeping charged (application/invoices
	// CorrectImportedSale).
	InvoiceImportCorrected = defineAction("invoices.invoice.import_corrected",
		"An issued invoice the bookkeeping import recorded from elsewhere had its lines worked out from a unit price rounded to the cent: its lines took, in place, the net and VAT its bookkeeping charged (read there again, or typed from its PDF), and its entry is posted again. Its number, dates, file and payments stay; no credit note is made and nothing is sent. Never in a closed year or filed VAT period. data: number, currency, source (bookkeeping or typed), gross_before_minor_units, gross_minor_units, net_before_minor_units, net_minor_units, vat_before_minor_units, vat_minor_units.")
	InvoiceReissued = defineAction("invoices.invoice.reissued",
		"An issued invoice made from a sales order, sent or booked in a filed period, came to another total than its order or put a line under another VAT code than its order line's: a credit note cancels it in full, a new invoice copied from the order replaces it (the order's invoice now), and its payments moved onto the new one; those are posted again. data: sales_order_id, reason (total or vat_code), credit_note_id, invoice_id (the new one), payments, repost (the documents posted again as type:id).")
)
