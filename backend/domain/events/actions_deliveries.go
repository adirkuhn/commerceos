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
	DeliveryPayoutPaid = defineAction("deliveries.payout.paid",
		"A courier was paid for a set of deliveries; none of them can be paid again. entity_id is the payout id. Its invoice is booked through incoming documents like any purchase invoice.")
	DeliveryRoutingConnected = defineAction("deliveries.routing.connected",
		"The shop saved its route planner (OpenRouteService) API key; delivery routes can be planned. entity_id is the tenant id. The key itself is never in the event.")
	DeliveryRoutingDisconnected = defineAction("deliveries.routing.disconnected",
		"The shop removed its route planner API key; stops stay in time-slot order. entity_id is the tenant id.")
	DeliveryPayoutVoided = defineAction("deliveries.payout.voided",
		"A courier payout was voided; its deliveries can be paid again. entity_id is the payout id.")
)
