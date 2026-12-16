package oms

import (
	"context"
	"time"
)

// SalesOrderActivity is one append-only, timestamped entry in a sales
// order's activity log -- replaces ad-hoc use of SalesOrder.CustomerNote
// (a single freeform, overwritable field meant for the customer's own
// note) for anything system-recorded, e.g. MyParcel order export/shipment
// creation/label print and their failures. Tied to both the order and the
// acting user so it can be listed from either side (see
// SalesOrderActivityRepository.ListByUser). Metadata is raw JSON, same
// convention as domain/outbox.Event.Payload -- callers marshal/unmarshal
// at the boundary rather than the domain type modeling every possible
// shape.
type SalesOrderActivity struct {
	ID           string
	TenantID     string
	SalesOrderID string
	// UserID is the external lm2 identity -- no local users table to FK
	// against, same convention as user_permissions/iam_user_groups (see
	// 074_unify_user_id_uuid.sql).
	UserID       string
	ActivityType string
	Summary      string
	Metadata     []byte
	CreatedAt    time.Time
}

type SalesOrderActivityRepository interface {
	Create(ctx context.Context, a *SalesOrderActivity) error
	// ListBySalesOrder returns every activity for the order, newest first
	// -- powers the order detail page's activity timeline.
	ListBySalesOrder(ctx context.Context, salesOrderID string) ([]SalesOrderActivity, error)
	// ListByUser returns every activity the given user acted on, across
	// all their orders, newest first -- powers the Users page's per-user
	// activity panel.
	ListByUser(ctx context.Context, userID string) ([]SalesOrderActivity, error)
}

// ActivityTypeMarkedPicked is logged when an order is marked picked in one
// action from the picking module's list mode (MarkOrderPickedUseCase).
const ActivityTypeMarkedPicked = "marked_picked"

// Order -> invoice rule activity types (application/orderrules): a rule
// made the order's invoice, could not finish it, or kept it as a draft
// for a line at 0% VAT. Metadata carries rule_name, invoice_id and, on
// failure, step and code; when kept, lines (how many at 0%).
const (
	ActivityTypeInvoiceByRule     = "invoice_by_rule"
	ActivityTypeInvoiceRuleFailed = "invoice_rule_failed"
	ActivityTypeInvoiceRuleHeld   = "invoice_rule_held"
)

// ActivityTypeUntaxedLinesTaxed is logged when a till sent priced lines
// without VAT and they were taxed at their product's code, else the
// shop's default (the till lacks the products' tax setting). Metadata
// carries lines, how many.
const ActivityTypeUntaxedLinesTaxed = "untaxed_lines_taxed"

// SystemUserID is the user of an activity nobody did by hand -- one the
// shop's own automation recorded.
const SystemUserID = "00000000-0000-0000-0000-000000000000"

// MyParcel activity types. The admin shows each in the reader's language
// by its type (Summary is the English fallback), so every distinct event
// needs its own type.
const (
	ActivityTypeShipmentCreated   = "myparcel_shipment_created"
	ActivityTypeShipmentFailed    = "myparcel_shipment_failed"
	ActivityTypeShipmentCancelled = "myparcel_shipment_cancelled"
	ActivityTypeOrderExported     = "myparcel_order_exported"
	// ActivityTypeOrderExportFailed: exporting the order failed while a
	// label was being created -- label creation carries on.
	ActivityTypeOrderExportFailed = "myparcel_order_export_failed"
	// ActivityTypeOrderExportError: a standalone order export failed.
	// (Rows from before ActivityTypeShipmentFailed existed may also mean a
	// failed shipment.)
	ActivityTypeOrderExportError = "myparcel_error"
)
