package events

// Deliveries actions (backend/application/deliveries).
var (
	DeliverySettingsUpdated = defineAction("deliveries.settings.updated",
		"The tenant's own-delivery settings changed. entity_id is the tenant id. changes: own_delivery_methods (shipping methods delivered by the shop itself, never a carrier label), cold_chain_category_ids (categories marked cold chain on the delivery list).")
)
