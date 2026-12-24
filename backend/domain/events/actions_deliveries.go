package events

// Deliveries actions (backend/application/deliveries).
var (
	DeliverySettingsUpdated = defineAction("deliveries.settings.updated",
		"The tenant's own-delivery settings changed. entity_id is the tenant id. changes: own_delivery_methods (legacy list, no longer read: own delivery now comes from shipping method mappings to the internal provider), cold_chain_category_ids (categories marked cold chain on the delivery list).")

	CourierCreated = defineAction("deliveries.courier.created",
		"A courier (a person or company paid to deliver the shop's orders) was added. entity_id is the courier id.")
	CourierUpdated = defineAction("deliveries.courier.updated",
		"A courier's details, VAT rate, rates or active flag changed. entity_id is the courier id. changes: the fields that changed.")
	CourierDeleted = defineAction("deliveries.courier.deleted",
		"A courier without deliveries was deleted. entity_id is the courier id.")
	DeliveryAssigned = defineAction("deliveries.assignment.assigned",
		"An order was given to a courier to deliver on a day. entity_id is the sales order id. changes: courier_id, delivery_date.")
	DeliveryUnassigned = defineAction("deliveries.assignment.unassigned",
		"An order was taken off its courier. entity_id is the sales order id.")
	DeliveryAssignmentUpdated = defineAction("deliveries.assignment.updated",
		"An assigned delivery's day or km changed. entity_id is the sales order id. changes: delivery_date, distance_meters.")
	DeliveryPayoutCreated = defineAction("deliveries.payout.created",
		"A payment to a courier was created (to pay) for a set of deliveries; none of them can be put on another payment. Its orders are then marked Completed. entity_id is the payout id. changes: courier_id, sales_order_ids, currency_code, subtotal_minor, vat_minor, total_minor.")
	DeliveryPayoutPaid = defineAction("deliveries.payout.paid",
		"A courier payment was marked paid. entity_id is the payout id. changes: invoice_reference, paid_on, note. The courier's invoice is booked through incoming documents like any purchase invoice.")
	DeliveryPayoutVoided = defineAction("deliveries.payout.voided",
		"A courier payment (to pay or paid) was voided; its deliveries can be paid again, its orders stay Completed. entity_id is the payout id.")
	DeliveryPayoutFileAdded = defineAction("deliveries.payout.file_added",
		"A proof of payment was attached to a courier payment. entity_id is the payout id. changes: file_id, file_name.")
	DeliveryPayoutFileRemoved = defineAction("deliveries.payout.file_removed",
		"A proof of payment was removed from a courier payment. entity_id is the payout id. changes: file_id, file_name.")
	DeliveryPayoutFileMadePrivate = defineAction("deliveries.payout.file_made_private",
		"A proof of payment of a courier payment, saved before private storage existed, was moved into private storage by cmd/move-private-files: the file is read only through the API from now on; its bytes are unchanged. entity_id is the payout id. data: file_id.")
)
