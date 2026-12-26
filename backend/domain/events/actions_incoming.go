package events

// Incoming documents (backend/application/incoming). Data never names the
// supplier, the reference or a file: ids, kinds and amounts only.
var (
	IncomingDocumentCreated = defineAction("incoming.document.created",
		"A purchase invoice, receipt, credit note or general document was added as a draft; entity_id is the document (data: kind, files, purchase_order_id and delivery_preselected when made from a purchase order's receiving).")
	IncomingDocumentUpdated = defineAction("incoming.document.updated",
		"A draft incoming document's details were changed; entity_id is the document (data: kind, lines).")
	IncomingDocumentRecategorised = defineAction("incoming.document.recategorised",
		"Lines of a booked incoming document without a category were given one; entity_id is the document (data: lines, how many).")
	IncomingPaymentBooked = defineAction("incoming.payment.booked",
		"A payment that waited for its bank transaction was matched with one, or booked on the account it was paid from (a lease, a loan, a write-off); entity_id is the payment (data: document_id; bank_transaction_id or ledger_account_id).")
	IncomingDocumentDeliverySet = defineAction("incoming.document.delivery_set",
		"A draft purchase order invoice was linked to one of the order's deliveries, or unlinked; entity_id is the document (data: delivery_id, empty when unlinked; repost_document_ids, the order's booked invoices without a delivery, which post again).")
	IncomingDocumentBooked = defineAction("incoming.document.booked",
		"An incoming document was booked and is fixed; entity_id is the document (data: kind, gross_minor_units as printed -- positive on a credit note, which the supplier owes back --, currency).")
	IncomingDocumentExchangeRateSet = defineAction("incoming.document.exchange_rate_set",
		"An exchange rate was typed in on a draft incoming document in another currency than the shop's, or cleared to take the rate of its date; entity_id is the document (data: currency, typed_in).")
	IncomingDocumentReopened = defineAction("incoming.document.reopened",
		"A booked incoming document without payments was unbooked: it went back to draft and posting reverses its entry; entity_id is the document (data: kind; changes: status booked -> draft).")
	IncomingDocumentDeleted = defineAction("incoming.document.deleted",
		"A draft incoming document was deleted with its files (a booked one is unbooked first), or a document was merged into another (incoming.document.merged); entity_id is the document (data: kind; merged_into when merged).")
	IncomingDocumentMerged = defineAction("incoming.document.merged",
		"Two documents that were one stored twice were merged by the shop: the other one's payments, bank match proposals, payment batch items, files (not one this one has already), purchase order receiving, mail, import links, source ids, custom field values and supplier memories moved onto this one, its empty fields were filled from the other, and the other was deleted (incoming.document.deleted); the entries of both, of the payments moved and of their bank transactions are posted again. entity_id is the document kept (data: merged_id, payments, files, repost: the documents posted again as type:id).")
	IncomingDocumentMarkedNotDuplicate = defineAction("incoming.document.marked_not_duplicate",
		"The shop said two documents suspected of being one stored twice are two different documents (Not a duplicate): both are kept and the pair is no longer suspected. entity_id is one document (data: other_id, the other).")
	IncomingDocumentSourceLinked = defineAction("incoming.document.source_linked",
		"A source delivered a document already stored (the same file mailed, uploaded or ordered again, or the same supplier and number with the same total from an import); it was linked to the stored one instead of being stored twice. entity_id is the document (data: source).")
	IncomingPaymentRecorded = defineAction("incoming.payment.recorded",
		"A payment of an incoming document was recorded by hand; entity_id is the payment (data: document_id, amount_minor_units, currency, paid_on, balance_minor_units).")
	IncomingPaymentDeleted = defineAction("incoming.payment.deleted",
		"A payment recorded by mistake was removed; entity_id is the payment (data: document_id, amount_minor_units; bank_transaction_id when it was paid from the bank).")
	IncomingAttachmentAdded = defineAction("incoming.attachment.added",
		"A file was attached to an incoming document; entity_id is the attachment (data: document_id, content_type, size_bytes).")
	IncomingDocumentReadRequested = defineAction("incoming.document.read_requested",
		"A draft incoming document's file is to be read (again); entity_id is the document.")
	IncomingDocumentRead = defineAction("incoming.document.read",
		"An incoming document's file was read and its draft filled in where it may be; entity_id is the document (data: status, source, filled, ai_reads = how often the document was sent to the AI connection so far).")
	IncomingDocumentReadLinesChosen = defineAction("incoming.document.read_lines_chosen",
		"The user chose between a draft incoming document's lines and the other lines a new reading of its file proposed; entity_id is the document (data: use = mine or reading, lines).")
	IncomingDocumentReadSupplierChosen = defineAction("incoming.document.read_supplier_chosen",
		"The sender read from a draft incoming document's file would have been made a new supplier while suppliers here have its name with nothing else to tell them apart (suggested, never linked by themselves), and the user chose: one of them, or a new supplier. entity_id is the document (data: use = existing or new, reason = name, suggested: the supplier ids suggested; changes: supplier_id when the draft got it).")
	IncomingEmailAdded = defineAction("incoming.email.added",
		"A mail's files were added as draft incoming documents; entity_id is the mail (data: documents; linked, its files stored already, linked to the documents holding them -- incoming.document.source_linked). Never the sender, subject or file names.")
	IncomingMailboxUpdated = defineAction("incoming.mailbox.updated",
		"The shop's mailbox for incoming documents was set up or changed; entity_id is the tenant (data: enabled, security). Never the server, user or password.")
	IncomingMailboxDeleted = defineAction("incoming.mailbox.deleted",
		"The shop's mailbox for incoming documents was removed; entity_id is the tenant.")
	IncomingMailboxChecked = defineAction("incoming.mailbox.checked",
		"The shop's mailbox for incoming documents was read; entity_id is the tenant (data: ok, mails, documents, skipped = mails that became no document, from an ignored sender or no bill; receipts = read receipts, never documents; error_code).")
	IncomingSenderIgnored = defineAction("incoming.sender.ignored",
		"An address or a whole domain was put on the shop's list of senders whose mails become no incoming documents; entity_id is the entry (data: domain = whether it is a whole domain; source = settings or document, document_id when the draft it came with was deleted with it -- incoming.document.deleted). Never the address.")
	IncomingSenderUnignored = defineAction("incoming.sender.unignored",
		"An address or domain was taken off the shop's list of ignored senders; its mails become documents again. entity_id is the entry (data: domain).")
	IncomingAttachmentDeleted = defineAction("incoming.attachment.deleted",
		"A file was removed from a draft incoming document; entity_id is the attachment (data: document_id).")
	IncomingAttachmentMadePrivate = defineAction("incoming.attachment.made_private",
		"An incoming document's file, saved before private storage existed, was moved into private storage by cmd/move-private-files: the file is read only through the API from now on; its bytes are unchanged. entity_id is the attachment (data: document_id).")
)

// Payments recorded twice (application/paydedupe): by two sources, or by
// a source and a bank match.
var (
	IncomingPaymentMerged = defineAction("incoming.payment.merged",
		"The shop found a payment recorded twice on an incoming document and removed the second (incoming.payment.deleted, data: merged_into); its source ids moved onto this one. entity_id is the payment kept (data: document_id, merged_id).")
	IncomingPaymentSourceLinked = defineAction("incoming.payment.source_linked",
		"A source (an import) delivered a payment the document has already (the same amount, dated at most two days apart); it was linked to the stored one instead of being recorded twice. entity_id is the payment (data: document_id, source).")
)
