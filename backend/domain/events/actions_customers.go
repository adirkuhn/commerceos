package events

// Customer actions (backend/application/customers). Personal data
// (name, email, phone, username, addresses, avatar, note) never travels in
// these events: changed personal fields are listed by name in
// data.changed_fields, without values -- read the customer by entity_id.
var (
	CustomerCreated = defineAction("customers.customer.created",
		"A customer was created. data: woo_customer_id, role, customer_type, client_number.")
	CustomerUpdated = defineAction("customers.customer.updated",
		"A customer changed (changes: woo_customer_id, role, ship_to_billing, customer_type, company_name, client_number, kvk_number, vat_number, payment_term_days, document_language). data.changed_fields: personal fields that changed (email, first_name, last_name, username, billing, shipping, avatar_url, customer_note), names only. data.reason from_order (with data.sales_order_id): a webshop order's VAT number was copied onto a customer that had none (changes: vat_number). data.reason from_billing_company (with data.source: customers or orders, the webshop import, or repair, the shop's company-name repair): a customer without a company name took its billing company as one; its type is not changed (changes: company_name). data.reason language_set: staff set the customer's language (documents and messages), for one or many customers at once; data.reason language_from_order (with data.sales_order_id): an order placed in a language filled in a customer that had none; data.reason language_from_message (with data.sales_order_id): staff chose a language for a message about the order and asked to remember it (changes: document_language).")
	CustomerContactPreferenceChanged = defineAction("customers.customer.contact_preference_changed",
		"How a customer wants to be told about their shipments changed (#344): email, whatsapp or both (changes: tracking_channel). The change is in the customer's contact history too.")
	CustomerPhoneCodeSent = defineAction("customers.customer.phone_code_sent",
		"A one-time code was sent by WhatsApp to a number the customer gave, to confirm it is theirs (#344). data: verification_id. The number is not in the event.")
	CustomerPhoneConfirmed = defineAction("customers.customer.phone_confirmed",
		"The customer confirmed a WhatsApp number, with its one-time code or by sending the shop a confirmation link from it; it is now their number and WhatsApp may reach them (#344). data: verification_id, method (code, link). The number is in the customer's contact history, not in the event.")
	CustomerPhoneLinkCreated = defineAction("customers.customer.phone_link_created",
		"A WhatsApp confirmation link was made for the customer: they confirm their number by sending the shop the message it opens (#344). data: verification_id.")
	EmailChangeRequested = defineAction("customers.email_change.requested",
		"A change of a customer's email address was asked; a confirmation link went to the new address, and the old one stays in use until staff approve (#344). data: customer_id. Addresses are in the request, not in the event.")
	EmailChangeConfirmed = defineAction("customers.email_change.confirmed",
		"The customer opened the confirmation link: the new address is theirs, and staff are asked to approve or refuse the change (#344). data: customer_id.")
	EmailChangeApproved = defineAction("customers.email_change.approved",
		"Staff approved an email change: the customer's email is now the new address, and the old address was told (#344). data: customer_id.")
	EmailChangeRefused = defineAction("customers.email_change.refused",
		"Staff refused an email change; the customer keeps the old address (#344). data: customer_id.")
	EmailChangeCancelled = defineAction("customers.email_change.cancelled",
		"An open email change was replaced by a newer one for the same customer (#344). data: customer_id.")
	CustomerWhatsAppStopped = defineAction("customers.customer.whatsapp_stopped",
		"The customer asked for no more WhatsApp messages: their number is no longer used until confirmed again, and shipment updates go by email (#344; changes: tracking_channel).")
	CustomerDeleted = defineAction("customers.customer.deleted",
		"A customer was deleted. data: woo_customer_id; merged_into when it was merged into another (customers.customer.merged).")
	CustomerMerged = defineAction("customers.customer.merged",
		"Two customers that were one stored twice were merged by the shop: the other one's orders, quotes, invoices, recurring invoices, contact persons, shipping addresses, WhatsApp messages, custom field values, import links and source ids moved onto this one, its empty fields were filled from the other, and the other was deleted (customers.customer.deleted); the journal entries that named the other are posted again naming this one. entity_id is the customer kept (data: merged_id, repost: the documents posted again as type:id, repost_all when there were too many to list).")

	// A company customer's contact persons; their names, email and phone are
	// personal data and stay out of the events.
	CustomerContactPersonAdded = defineAction("customers.contact_person.added",
		"A contact person was added to a company customer. data: customer_id.")
	CustomerContactPersonUpdated = defineAction("customers.contact_person.updated",
		"A contact person changed. data: customer_id, changed_fields (names only).")
	CustomerContactPersonRemoved = defineAction("customers.contact_person.removed",
		"A contact person was removed. data: customer_id.")

	// A customer's shipping addresses; the address itself is personal data
	// and stays out of the events.
	CustomerShippingAddressAdded = defineAction("customers.shipping_address.added",
		"A shipping address was added to a customer. data: customer_id, default (whether it is the default now).")
	CustomerShippingAddressUpdated = defineAction("customers.shipping_address.updated",
		"A shipping address changed. data: customer_id, changed_fields (names only).")
	CustomerShippingAddressRemoved = defineAction("customers.shipping_address.removed",
		"A shipping address was removed. data: customer_id.")
	CustomerShippingAddressDefaultChanged = defineAction("customers.shipping_address.default_changed",
		"Another of a customer's shipping addresses became the default (entity_id). data: customer_id.")
)
