package inventory

import "time"

// Batch status values. A batch starts Active and is flipped to Expired by
// the scheduler's auto-expire job (see application/inventory.ExpireBatchUseCase)
// once its ExpiryDate is more than tenant_settings.batch_expiry_threshold_days
// in the past. This is a distinct, persisted signal from the live
// ExpiryDate-vs-now() check computeStockLevel does on every read — Status
// only drives the expired-batch review queue, never the sync-quantity math.
const (
	BatchStatusActive  = "active"
	BatchStatusExpired = "expired"
)

// Batch is an optional finer-grained tracking unit for a SKU's stock —
// a lot received at a given time, in a given warehouse, with an optional
// expiry. Its current quantity is never stored on the batch itself; it's
// derived by summing the StockMovement ledger entries that reference it
// (see StockMovementRepository.ListByBatch / application layer). Movements
// against a SKU don't have to reference a batch at all — plain, un-lotted
// stock (e.g. a bulk import with no batch/expiry info) is a StockMovement
// with BatchID nil.
type Batch struct {
	ID          string
	TenantID    string
	SKUID       string
	WarehouseID string
	LotNumber   string
	ExpiryDate  *time.Time
	ReceivedAt  time.Time
	// Status is one of the BatchStatus* constants above.
	Status string
	// ReviewedAt is set once a user has acted on this batch from the
	// expired-batch review queue (write-off, extend, or dismiss) --
	// ListPendingReview only returns rows where this is still nil, even
	// after Status flips back to Active or Status stays Expired forever
	// (the dismiss case). See application/inventory's
	// WriteOffExpiredBatchUseCase / ExtendBatchExpiryUseCase /
	// DismissExpiredBatchUseCase.
	ReviewedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// Quantity is transient -- populated by ListBatchesUseCase from the
	// StockMovement ledger, never persisted on the batch row itself (see
	// the type doc comment above).
	Quantity int64
	// IsGeneralLedger marks a synthesized row (ID/LotNumber/ExpiryDate all
	// zero-value) representing a warehouse's un-lotted stock rather than a
	// real batch -- see ListBatchesUseCase.
	IsGeneralLedger bool
	// PurchaseOrderLineItemID is nil unless this batch was created by
	// receiving against a specific procurement.PurchaseOrderLineItem --
	// nil for manual stock-ins, POS-originated batches, or anything else
	// with no PO behind it. Set once at batch creation, never updated.
	PurchaseOrderLineItemID *string
	// LandedCostMinorUnits is this batch's per-unit cost, same
	// smallest-currency-unit convention as pms.SKU.PriceMinorUnits: the
	// PO line item's UnitCostMinorUnits plus this batch's proportional
	// share of that purchase order's shipping/fee/other-charge lines (see
	// application/procurement's landed-cost allocation). Nil when the
	// batch didn't originate from a PO (PurchaseOrderLineItemID nil) or
	// the caller didn't supply a cost -- pms's cost-price rollup simply
	// skips batches with no cost basis rather than treating nil as zero.
	LandedCostMinorUnits *int64
}

// ExpiredBefore: a real batch whose expiry date is before day (a date at
// midnight UTC). A general-ledger row or a batch without expiry never is.
func (b Batch) ExpiredBefore(day time.Time) bool {
	if b.IsGeneralLedger || b.ExpiryDate == nil {
		return false
	}
	e := b.ExpiryDate.UTC()
	return time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, time.UTC).Before(day)
}
