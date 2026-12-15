package events

// Supplier actions (backend/application/suppliers).
var (
	SupplierCreated = defineAction("suppliers.supplier.created",
		"A supplier was created. data: name, status.")
	SupplierUpdated = defineAction("suppliers.supplier.updated",
		"A supplier's details changed (changes: name, email, phone, country, lead_time_days, status, notes).")
	SupplierDeleted = defineAction("suppliers.supplier.deleted",
		"A supplier was deleted. data: name; merged_into when it was merged into another (suppliers.supplier.merged).")
	SupplierMerged = defineAction("suppliers.supplier.merged",
		"Two suppliers that were one stored twice were merged by the shop: the other one's purchase orders, incoming documents, cost entries, product aliases, learnt categories, custom field values, import links and source ids moved onto this one, its empty fields were filled from the other, and the other was deleted (suppliers.supplier.deleted); the journal entries that named the other are posted again naming this one. entity_id is the supplier kept (data: merged_id, repost: the documents posted again as type:id, repost_all when there were too many to list).")
)
