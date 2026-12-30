package events

// Shipping actions (backend/application/shipping).
var (
	ShipmentCreated = defineAction("shipping.shipment.created",
		"A shipping label was created with the carrier (MyParcel). data: sales_order_id, connection_id, carrier, external_shipment_id, barcode, package_type, insured.")
	// ShipmentStageReached: the parcel reached a point of its journey the
	// customer is told about, once per shipment and stage (#343). data:
	// sales_order_id, stage, status_code, status_main, message_key.
	ShipmentStageReached = defineAction("shipping.shipment.stage_reached",
		"A shipment reached a stage the customer is told about (label created, with the carrier, out for delivery, at a pickup point, delivered, problem), once per shipment and stage, never after a later stage. data: sales_order_id, stage, status_code, status_main, message_key.")
	// ShipmentDeliveryWindowChanged: the carrier said when it expects to
	// deliver (#387). Never a message of its own.
	ShipmentDeliveryWindowChanged = defineAction("shipping.shipment.delivery_window_changed",
		"The carrier gave a new expected delivery time for a shipment (MyParcel's delivery_moment), read with its status. It sends no message of its own: the parcel messages show it. data: sales_order_id. changes: delivery_window_start, delivery_window_end (RFC 3339, in the delivery address's time zone), delivery_window_type (expected or estimated).")
	// ShipmentPickupPointChanged: the carrier named the pickup point a
	// parcel waits at (#407). Never a message of its own.
	ShipmentPickupPointChanged = defineAction("shipping.shipment.pickup_point_changed",
		"The carrier named the pickup point a shipment waits at (MyParcel's location at status 8, with a full address), read with its status. It sends no message of its own: \"Ready at the pickup point\" shows it. data: sales_order_id. changes: pickup_point_name, pickup_point_address.")
	ShipmentCancelled = defineAction("shipping.shipment.cancelled",
		"A shipment was cancelled in CommerceOS so a corrected one can be made. data: sales_order_id, deleted_on_carrier (false when the carrier refused, so its label may still exist), note.")
	FulfilmentOrderExported = defineAction("shipping.fulfilment_order.exported",
		"A sales order was exported to MyParcel as a fulfilment order. data: sales_order_id, connection_id, myparcel_uuid, status.")
	ShippingSettingsUpdated = defineAction("shipping.connection_settings.updated",
		"A shipping connection's defaults changed. entity_id is the connection id. changes: default_carrier, default_package_type, default_label_format, default_label_size, default_signature_required, default_only_recipient, insure_by_default, myparcel_account_id, myparcel_shop_id, auto_print_enabled, export_order_to_myparcel.")
	CarrierOverrideUpdated = defineAction("shipping.carrier_override.updated",
		"A carrier's per-connection option overrides were set. entity_id is the connection id. data: carrier. changes: package_type, signature_required, only_recipient, insure_by_default, tracking_url_template.")
	ShippingPreferencesUpdated = defineAction("shipping.preferences.updated",
		"The tenant's default shipping connection (used by packing) or turned-off providers changed. entity_id is the tenant id. changes: default_connection_id (null = not chosen, the oldest shipping connection is used), disabled_providers (connection ids or internal, never suggested or offered in packing).")
	CarrierCreated = defineAction("shipping.carrier.created",
		"The shop added a carrier of its own (next to the built-in ones). entity_id is the carrier id. data: name.")
	CarrierUpdated = defineAction("shipping.carrier.updated",
		"One of the shop's own carriers was renamed. entity_id is the carrier id. changes: name.")
	CarrierDeleted = defineAction("shipping.carrier.deleted",
		"One of the shop's own carriers, not used by any mapping, was deleted. entity_id is the carrier id.")
	MethodMappingCreated = defineAction("shipping.method_mapping.created",
		"A shop shipping method was mapped to a carrier and an ordered list of providers. entity_id is the mapping id. data: shipping_method, carrier, providers.")
	MethodMappingUpdated = defineAction("shipping.method_mapping.updated",
		"A shipping-method mapping changed. entity_id is the mapping id. changes: shipping_method, carrier, providers.")
	MethodMappingDeleted = defineAction("shipping.method_mapping.deleted",
		"A shipping-method mapping was deleted; orders with that method fall back to the default connection. entity_id is the mapping id. data: shipping_method.")
	ShippingAddressesUpdated = defineAction("shipping.addresses.updated",
		"The tenant's label sender address or return address changed. entity_id is the tenant id. changes: sender_address, return_address (null = not set: the sender falls back to the company profile address, returns go to the sender).")
	HandoverConfirmed = defineAction("shipping.handover.confirmed",
		"Packed orders were handed over to a courier of the shop or a carrier's driver. entity_id is the handover id. data: handler (courier:<id> or carrier:<key>), courier_id, carrier, sales_order_ids, shipment_ids. A consumer then assigns the orders to the courier and marks them Shipped.")
	WebhookEventRedispatched = defineAction("shipping.webhook_event.redispatched",
		"Someone retried dispatching a stored carrier/channel webhook. data: provider, topic, status (processed or failed), error. What the webhook itself changed raises its own events.")
)
