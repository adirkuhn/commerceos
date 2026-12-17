package events

// SalesOrderStatusChanged is raised whenever a SalesOrder's Status field
// actually transitions (never on creation, never a no-op write of the same
// value already there) -- see application/oms.UpdateSalesOrderUseCase,
// which is the one place Status ever changes, whatever the caller (a
// manual edit, a bulk update, or ImportWooOrdersUseCase routing a Woo
// order's own status change back through here). Consumers (see
// infrastructure/consumers.SalesOrderStatusChangedConsumer) re-fetch the
// order's *current* Source/Status to decide whether/how to push it to that
// order's own channel -- the event carries only the id, not a status
// snapshot, since a snapshot could be stale by the time it's processed
// (same convention as ProductChanged). Changes records the transition
// itself (status, before and after) for the order's history, which is the
// one place a status change is listed (oms.sales_order.updated leaves it
// out); Data.reason says why when it was not a plain update (refund_issued).
type SalesOrderStatusChanged struct {
	Base
	TenantID     string                 `json:"tenant_id"`
	SalesOrderID string                 `json:"sales_order_id"`
	Changes      map[string]FieldChange `json:"changes,omitempty"`
	Data         map[string]any         `json:"data,omitempty"`
}

func (SalesOrderStatusChanged) EventName() string { return "oms.sales_order.status_changed" }
