package events

// Inventory actions -- warehouses and stock batches (backend/application/inventory).
// Stock movements themselves raise inventory.stock.changed.
var (
	WarehouseCreated = defineAction("inventory.warehouse.created",
		"A warehouse was created. data: name, country, active.")
	WarehouseUpdated = defineAction("inventory.warehouse.updated",
		"A warehouse changed (changes: name, address1, address2, city, province, zip, country, phone, active).")
	WarehouseDeleted = defineAction("inventory.warehouse.deleted",
		"A warehouse was deleted. data: name.")
	BatchCreated = defineAction("inventory.batch.created",
		"A stock batch (lot) was created. data: sku_id, warehouse_id, lot_number, expiry_date.")
	BatchDeleted = defineAction("inventory.batch.deleted",
		"An unused stock batch was deleted. data: sku_id, warehouse_id, lot_number.")
	BatchExpiryAcknowledged = defineAction("inventory.batch_expiry.acknowledged",
		"A batch close to expiry was marked as seen for one close-to-expiry window: that window's list and email report skip it until it reaches the next window. data: window_days, sku_id, warehouse_id, lot_number.")
	BatchExpiryUnacknowledged = defineAction("inventory.batch_expiry.unacknowledged",
		"A batch's close-to-expiry acknowledgement was undone; it shows in that window's list and report again. data: window_days, sku_id, warehouse_id, lot_number.")
	BatchReviewed = defineAction("inventory.batch.reviewed",
		"An expired batch was dealt with and leaves the expiry review list. data: sku_id, warehouse_id, outcome -- dismissed (kept as is), written_off (remaining stock written off as lost) or discarded (a quantity discarded by hand).")
	DiscardRecordPhotoMadePrivate = defineAction("inventory.discard_record.photo_made_private",
		"A discard's photo, saved before private storage existed, was moved into private storage by cmd/move-private-files: the file is read only through the API from now on; its bytes are unchanged. entity_id is the discard record.")
	// #341: staff alerts, once as a product's stock crosses a line.
	ProductStockLowReached = defineAction("inventory.product_stock.low_reached",
		"A product's total stock (every SKU, every warehouse) fell to its low stock line or below, still above 0; told once until it is back above the line. entity_id is the product. data: product_name, sku (the SKU whose stock changed), image_url, quantity, threshold, product_url.")
	ProductStockOutReached = defineAction("inventory.product_stock.out_reached",
		"A product's total stock fell to 0 or less; told once until it is back above 0 (a drop straight from normal is this one only). entity_id is the product. data: product_name, sku, image_url, quantity, threshold, product_url.")
)
