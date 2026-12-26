package oms

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// SalesOrderSortField is the allow-list of columns List can sort by --
// kept as a closed type (rather than a raw string) so an invalid/unknown
// value can never reach the repository's ORDER BY clause.
type SalesOrderSortField string

const (
	SalesOrderSortOccurredAt SalesOrderSortField = "occurred_at"
	SalesOrderSortCustomer   SalesOrderSortField = "customer"
	SalesOrderSortSource     SalesOrderSortField = "source"
	SalesOrderSortStatus     SalesOrderSortField = "status"
	SalesOrderSortTotal      SalesOrderSortField = "total"
	// SalesOrderSortDelivery is the booked delivery appointment: date, then
	// slot start; orders without one last. Internal (the frozen queue).
	SalesOrderSortDelivery SalesOrderSortField = "delivery"
)

type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

type ListSalesOrdersFilter struct {
	Limit  int
	Offset int
	// SortBy/SortDir empty means the repository's default (occurred_at,
	// desc -- newest first).
	SortBy  SalesOrderSortField
	SortDir SortDirection
	// NeedsStockReview/NeedsSKUReview nil means "don't filter on this" --
	// set to a non-nil true to power the "Stock Issues"/"Unmatched SKUs"
	// admin pages, which list only flagged orders.
	NeedsStockReview *bool
	NeedsSKUReview   *bool
	// Source empty means "don't filter on this" -- non-empty narrows to
	// those sources only (OR'd together, same convention as Status). Used
	// by cmd/repair-stock-review-flags to scan only WooCommerce-sourced
	// orders, and by the Sales Orders page's channel filter.
	Source []SalesOrderSource
	// Fulfilled nil means "don't filter on this" -- false powers the
	// picking scanner app's "unfulfilled orders" search; also usable from
	// the OMS Orders page's own filter.
	Fulfilled *bool
	// Packed nil means "don't filter on this" -- combined with fulfilled=
	// true, false powers the packing screens' "orders ready to pack" search
	// (see SalesOrder.Packed's doc).
	Packed *bool
	// AwaitingPacking true narrows to the packing queue -- the SQL form of
	// SalesOrder.CanStartPacking: not packed, not a POS sale, and still in a
	// pickable status (see PickableStatuses), picked or not. Orders being
	// picked right now are included; the queue shows them locked (see
	// QueueEntry). false means "don't filter on this".
	AwaitingPacking bool
	// AwaitingPicking true narrows to the picking queue -- the SQL form of
	// SalesOrder.CanMarkPicked: not yet picked (Fulfilled false), still in a
	// pickable status, and not a POS sale. false means "don't filter on
	// this".
	AwaitingPicking bool
	// Status empty means "don't filter on this". Non-empty narrows to those
	// statuses only -- powers the picking screens' exclusion of
	// completed/cancelled/refunded/failed orders (a terminal-status order
	// must never be offered for picking, regardless of its Fulfilled flag).
	Status []SalesOrderStatus
	// CustomerID nil means "don't filter on this" -- set to narrow to one
	// customer's orders, e.g. the Customer detail page's order history and
	// lifetime-spend figures. Guest orders (SalesOrder.CustomerID nil) never
	// match a non-nil filter value.
	CustomerID *string
	// QuoteID nil means "don't filter on this" -- set to list the orders
	// created from one quote.
	QuoteID *string
	// RefundOpen true narrows to orders with a refund still to be paid
	// back to the customer (a SalesOrderRefund in RefundStateOpen). false
	// means "don't filter on this".
	RefundOpen bool
	// SalesChannelID nil means "don't filter on this" -- set to narrow to
	// one internal storefront channel, e.g. a logged-in customer's account
	// order history (application/storefront.ListAccountOrdersUseCase),
	// same channel-isolation rule LookupOrderUseCase's own doc comment
	// enforces for guest lookup: a B2C channel must never surface a B2B
	// order, or vice versa.
	SalesChannelID *string
	// ShipDueOnOrBefore nil means "don't filter on this". Set to a calendar
	// date (only its Y/M/D matter) to narrow to orders that must ship by
	// then and haven't left yet: ShipByDate set and on or before that date,
	// still in a pickable status (processing/on-hold -- shipped, completed
	// and cancelled orders have left or never will), not a POS sale. Picked
	// or packed orders still count: the parcel is only gone once the
	// carrier has it. Powers the Today page's "orders to ship today" count
	// and the Sales Orders list's ship_due filter, with today's date in the
	// tenant's reporting timezone.
	ShipDueOnOrBefore *time.Time
	// DeliveryFrom/DeliveryTo nil means "don't filter on this". Set to
	// narrow to orders with a booked own delivery (SalesOrder.LocalDelivery)
	// on a day inside the range, both ends inclusive; only their Y/M/D
	// matter. Either end may be open.
	DeliveryFrom *time.Time
	DeliveryTo   *time.Time
	// DeliveryRun nil means "don't filter on this" -- see
	// DeliveryRunFilter; powers the Deliveries page, its routes and the
	// driver's list.
	DeliveryRun *DeliveryRunFilter
	// DeliveryUnscheduled true narrows to orders without a booked own
	// delivery day (the frozen queue's "not scheduled" orders). false
	// means "don't filter on this".
	DeliveryUnscheduled bool
	// Frozen nil means "don't filter on this" -- see FrozenFilter;
	// powers the picking/packing queues' regular and frozen views.
	Frozen *FrozenFilter
	// Search empty means "don't filter on this" -- otherwise narrows to
	// orders whose number or billing customer's name contains it, accents
	// and case aside (the picking queue's search, q).
	Search string
}

// DeliveryRunFilter narrows to one day's own-delivery run: the orders a
// courier is assigned for Date, plus the orders booked (LocalDelivery) for
// Date that aren't assigned for another day. When both exist the
// assignment's day wins -- it is the courier's plan, the shop moved the
// order. Only Date's Y/M/D matter. An order on the run must be in Status,
// or in AssignedStatus and assigned to a courier (an order still to be
// paid goes out only when a courier has it: cash or invoice on delivery).
// Both empty: any status.
type DeliveryRunFilter struct {
	Date           time.Time
	Status         []SalesOrderStatus
	AssignedStatus []SalesOrderStatus
}

type SalesOrderRepository interface {
	Create(ctx context.Context, o *SalesOrder) error
	FindByID(ctx context.Context, id string) (*SalesOrder, error)
	// FindByNumber looks up a sale by its human-facing Number -- a payment
	// webhook's own reference back to the order it paid for (Stripe's
	// client_reference_id, Revolut's merchant_order_ext_ref) is always this
	// Number, never the internal ID. Nil (not an error) when none exists.
	FindByNumber(ctx context.Context, number string) (*SalesOrder, error)
	// List returns every sales order for the current tenant (RLS-scoped),
	// newest first, paginated.
	List(ctx context.Context, filter ListSalesOrdersFilter) ([]SalesOrder, int64, error)
	// Search returns up to limit sales orders whose order number or billing
	// name matches query -- number/name matching is accent-insensitive +
	// typo-tolerant (pg_trgm), same convention as
	// pms.ProductRepository.List's Search filter. Ranked best match first.
	// Powers global search (Cmd+K). Empty query returns nil, not an error.
	Search(ctx context.Context, query string, limit int) ([]SalesOrder, error)
	// ListByConnection returns every order imported through this connection
	// (its origin, COM-15) -- used by "delete all imported
	// products" to find that connection's own orders. Unpaginated, same
	// convention as channels.ProductChannelListingRepository.ListByConnection.
	ListByConnection(ctx context.Context, connectionID string) ([]SalesOrder, error)
	// Update patches header fields (status, customer, billing/shipping,
	// note, NeedsStockReview, NeedsSKUReview) -- never line items, which
	// are immutable once created (see UpdateSalesOrderUseCase's doc), and
	// never StockDecremented, which must only ever change through
	// TrySetStockDecremented's conditional write.
	Update(ctx context.Context, id string, fields map[string]any) error
	// TrySetStockDecremented atomically flips StockDecremented from
	// `from` to `to`, only if the row's current value is still `from` --
	// see the implementation's doc for why this can't be a plain field in
	// Update's fields map (the double-decrement race it closes).
	TrySetStockDecremented(ctx context.Context, id string, from, to bool) (bool, error)
	Delete(ctx context.Context, id string) error
}

// SalesOrderCounter counts the orders a ListSalesOrdersFilter matches --
// exactly the rows SalesOrderRepository.List would return across every page
// (Limit/Offset/SortBy/SortDir are ignored), without loading them. Backs the
// dashboard's "Today" work-queue counts, so each count uses the very filter
// its own page lists with (AwaitingPicking, AwaitingPacking,
// NeedsStockReview, NeedsSKUReview).
type SalesOrderCounter interface {
	Count(ctx context.Context, filter ListSalesOrdersFilter) (int64, error)
}

// SalesOrderDayCounter counts the orders a ListSalesOrdersFilter matches
// per booked delivery day, earliest first, the orders without one last
// (Date nil) -- the frozen queue's day chips. Days without orders are
// left out.
type SalesOrderDayCounter interface {
	CountByDeliveryDay(ctx context.Context, filter ListSalesOrdersFilter) ([]DeliveryDayCount, error)
}

// ChannelRevenue is one row of DashboardSalesReportRepository.RevenueByChannelSince
// -- total revenue for one source (channel) within the queried window,
// already narrowed to a single currency by the caller.
type ChannelRevenue struct {
	Source          SalesOrderSource
	TotalMinorUnits int64
}

// ProductSales is one row of DashboardSalesReportRepository.TopProductsSince
// -- SKUID/SKUCode/ProductName are read straight off the line item's own
// Name/SKUCode snapshot (see SalesOrderLineItem's doc), not joined from
// pms, so a since-renamed or deleted product still reports correctly.
// SKUID is nil for an adhoc/unmatched line item, same convention as
// SalesOrderLineItem.SKUID.
type ProductSales struct {
	SKUID             *string
	SKUCode           string
	ProductName       string
	QuantitySold      int64
	RevenueMinorUnits int64
}

// DashboardSalesReportRepository backs the dashboard's revenue/channel/
// top-products figures -- read-only aggregate queries over sales_orders
// and sales_order_line_items, scoped to orders whose status counts as
// revenue (see SalesOrderStatus.CountsAsRevenue / RevenueCountingStatuses;
// a pending/cancelled/refunded/failed order was never real revenue) and to
// a single currency (a tenant reporting in more than one currency has
// orders outside that currency excluded from these figures entirely --
// see application/dashboard.GetDashboardStatsUseCase's doc).
type DashboardSalesReportRepository interface {
	RevenueSince(ctx context.Context, since time.Time, currencyCode string) (int64, error)
	RevenueByChannelSince(ctx context.Context, since time.Time, currencyCode string) ([]ChannelRevenue, error)
	// TopProductsSince ranks by quantity sold (currency-agnostic), highest
	// first, limited to `limit` rows.
	TopProductsSince(ctx context.Context, since time.Time, currencyCode string, limit int) ([]ProductSales, error)
}

// SalesOrderPaymentRepository stores a SalesOrder's Payments -- written
// once, in the same transaction that creates the order, never changed.
type SalesOrderPaymentRepository interface {
	// CreateForSalesOrder stores o.Payments for o (its ID and TenantID must
	// be set), keeping their order.
	CreateForSalesOrder(ctx context.Context, o *SalesOrder) error
	// ListBySalesOrder returns the order's payments in the order they were
	// taken -- empty (not an error) when it has none.
	ListBySalesOrder(ctx context.Context, salesOrderID string) (SalesOrderPayments, error)
	// DeleteBySalesOrder removes the order's payments (its payment was
	// removed); none is not an error.
	DeleteBySalesOrder(ctx context.Context, salesOrderID string) error
}

type SalesOrderLineItemRepository interface {
	Create(ctx context.Context, li *SalesOrderLineItem) error
	FindByID(ctx context.Context, id string) (*SalesOrderLineItem, error)
	// ListBySalesOrder is an order's goods lines (products and free
	// lines), never its charges.
	ListBySalesOrder(ctx context.Context, salesOrderID string) ([]SalesOrderLineItem, error)
	// ListAllBySalesOrder is every line of an order: its goods, then its
	// charges (shipping, fees).
	ListAllBySalesOrder(ctx context.Context, salesOrderID string) ([]SalesOrderLineItem, error)
	// ChargeTotalsBySalesOrders adds up the charge lines of each of a page
	// of orders, in one read; an order without charges is left out.
	ChargeTotalsBySalesOrders(ctx context.Context, salesOrderIDs []string) (map[string]ChargeTotals, error)
	DeleteBySalesOrder(ctx context.Context, salesOrderID string) error
	// Update patches a line item's mutable fields -- today only SKUID
	// (LinkLineItemSKUUseCase) and StockStatus (RetryStockDecrementUseCase,
	// ImportWooOrdersUseCase, UpdateSalesOrderUseCase). Everything else
	// about a line item is immutable once created (see SalesOrderRepository
	// .Update's doc).
	Update(ctx context.Context, id string, fields map[string]any) error
}

// SalesOrderLineItemStockMovement links a line item to the stock movement
// it caused -- see the migration's doc comment for why this is a dedicated
// link table rather than a column on stock_movements.
type SalesOrderLineItemStockMovement struct {
	ID                   string
	TenantID             string
	SalesOrderLineItemID string
	StockMovementID      string
	// BatchID and QuantityDelta mirror the linked StockMovement's own
	// fields at the time it was created -- denormalized so a restock can
	// reverse exactly what was actually decremented (which real batch, how
	// much) without a second lookup into stock_movements. nil BatchID means
	// the general/un-lotted ledger, same convention as inventory.Batch.
	BatchID       *string
	QuantityDelta int64
	CreatedAt     time.Time
}

// LineItemBatch is how much of a line item's stock was taken from one
// batch (lot): the net of every movement linked to the line on that
// batch, so a restock that put some back is already subtracted. Stock
// taken from the general, un-lotted ledger has no batch and no
// LineItemBatch.
type LineItemBatch struct {
	LineItemID string
	BatchID    string
	LotNumber  string
	ExpiryDate *time.Time
	Quantity   int64
}

// LineItemBatchReader reads which batches the given line items took their
// stock from, keyed by line item id, soonest expiry first: one query for
// every line, a line with nothing taken from a batch is absent.
type LineItemBatchReader interface {
	BatchesByLineItems(ctx context.Context, lineItemIDs []string) (map[string][]LineItemBatch, error)
}

type SalesOrderLineItemStockMovementRepository interface {
	Create(ctx context.Context, l *SalesOrderLineItemStockMovement) error
	// ListByLineItem returns every movement linked to lineItemID, in the
	// order they were created -- used to reverse a decrement batch-by-batch
	// when an order restocks (see application/oms's restock helpers).
	ListByLineItem(ctx context.Context, lineItemID string) ([]SalesOrderLineItemStockMovement, error)
	// ExistsForLineItem reports whether lineItemID already has a recorded
	// stock movement linked to it -- used by
	// cmd/repair-stock-review-flags to distinguish a line item whose
	// decrement genuinely never ran (the bug this repairs) from one that
	// already succeeded.
	ExistsForLineItem(ctx context.Context, lineItemID string) (bool, error)
}

type PickingSessionRepository interface {
	Create(ctx context.Context, s *PickingSession) error
	FindByID(ctx context.Context, id string) (*PickingSession, error)
	// FindActiveBySalesOrder returns the order's current in_progress or
	// paused session, if any -- StartOrResumePickingUseCase reuses it
	// instead of creating a duplicate. Nil (not an error) when none exists.
	FindActiveBySalesOrder(ctx context.Context, salesOrderID string) (*PickingSession, error)
	Update(ctx context.Context, s *PickingSession) error
	// AcquireLock claims (or refreshes) the session's lock for userID,
	// unconditionally -- callers must check PickingSession.LockedBy/
	// LockedAt themselves first (see StartOrResumePickingUseCase/
	// TouchPickingSessionUseCase) before calling this. A dedicated
	// map-based update, not Update, because Update's struct-based
	// .Updates() silently skips nil-pointer (zero-value) fields -- it
	// could never clear LockedBy back to NULL on release. Sets LockedSince
	// to at only when the holder changes, so heartbeats keep it.
	AcquireLock(ctx context.Context, id, userID string, at time.Time) error
	// ReleaseLock clears the session's lock unconditionally -- see
	// AcquireLock's doc for why this can't just be Update.
	ReleaseLock(ctx context.Context, id string) error
	// ListOpenBySalesOrders returns the in_progress/paused sessions of the
	// given orders -- the packing queue's lock lookup for one page.
	ListOpenBySalesOrders(ctx context.Context, salesOrderIDs []string) ([]PickingSession, error)
}

type PickScanRepository interface {
	Create(ctx context.Context, s *PickScan) error
	// ListBySession returns every scan for the session in ScannedAt order
	// (oldest first) -- CompletePickingUseCase's replay depends on this
	// ordering.
	ListBySession(ctx context.Context, sessionID string) ([]PickScan, error)
	// MarkReplayed records that CompletePickingUseCase's replay applied
	// this row for real -- see PickScan.ReplayedAt's doc.
	MarkReplayed(ctx context.Context, id string, replayedAt time.Time) error
	// MarkShippedWithout is MarkReplayed for a substitute or extra item
	// staff chose to ship without -- see PickScan.ShippedWithout.
	MarkShippedWithout(ctx context.Context, id string, replayedAt time.Time) error
	// Delete removes a staged row before it's ever been replayed -- see
	// DeletePickScanUseCase, mirrors procurement.BookingScanRepository.Delete.
	Delete(ctx context.Context, id string) error
}

// PackingSessionRepository mirrors PickingSessionRepository exactly -- see
// that interface's doc comments, identical here.
type PackingSessionRepository interface {
	Create(ctx context.Context, s *PackingSession) error
	FindByID(ctx context.Context, id string) (*PackingSession, error)
	// FindActiveBySalesOrder returns the order's current in_progress
	// session, if any. Nil (not an error) when none exists.
	FindActiveBySalesOrder(ctx context.Context, salesOrderID string) (*PackingSession, error)
	Update(ctx context.Context, s *PackingSession) error
	AcquireLock(ctx context.Context, id, userID string, at time.Time) error
	ReleaseLock(ctx context.Context, id string) error
	// ListActiveBySalesOrders returns the in_progress sessions of the given
	// orders -- the packing queue's lock lookup for one page.
	ListActiveBySalesOrders(ctx context.Context, salesOrderIDs []string) ([]PackingSession, error)
}

// PackingCustomerMessageRepository keeps what packing tells the customer
// (#297): staff's choice per session, and what it covered.
type PackingCustomerMessageRepository interface {
	// SaveCustomerMessage stores staff's choice, note and the message's
	// language ("" none chosen) on the session.
	SaveCustomerMessage(ctx context.Context, sessionID string, notify bool, note string, language locale.Locale) error
	// LatestCompletedBySalesOrder is the order's last completed packing
	// session; nil (no error) when none.
	LatestCompletedBySalesOrder(ctx context.Context, salesOrderID string) (*PackingSession, error)
	// RefundToldToCustomer reports whether a packing session of the order
	// with the customer message on refunded (part of) the line.
	RefundToldToCustomer(ctx context.Context, salesOrderID, lineItemID string) (bool, error)
}

// PackScanRepository is PickScanRepository without the replay bookkeeping
// (see PackScan's doc comment for why none is needed).
type PackScanRepository interface {
	Create(ctx context.Context, s *PackScan) error
	// ListBySession returns every scan for the session in ScannedAt order.
	ListBySession(ctx context.Context, sessionID string) ([]PackScan, error)
	// Delete removes a scan -- see DeletePackScanUseCase.
	Delete(ctx context.Context, id string) error
	// MarkReplayed records that CompletePackingUseCase applied this row's
	// order change -- see PackScan.ReplayedAt.
	MarkReplayed(ctx context.Context, id string, replayedAt time.Time) error
	// MarkShippedWithout -- see PickScanRepository.MarkShippedWithout.
	MarkShippedWithout(ctx context.Context, id string, replayedAt time.Time) error
	// SessionIDsWithScans returns which of the given sessions have at least
	// one scan -- see PackingSession.BlocksPicking.
	SessionIDsWithScans(ctx context.Context, sessionIDs []string) ([]string, error)
}

// MissingPaymentInfoCursor resumes a MissingPaymentInfoLister listing after
// the last order already seen (newest first: OccurredAt desc, ID desc).
type MissingPaymentInfoCursor struct {
	OccurredAt time.Time
	ID         string
}

// MissingPaymentInfoLister finds one channel connection's orders that went
// through a payment (SalesOrderStatus.ExpectsPaymentRecord) yet carry no
// transaction id and no paid date -- e.g. imported while pending, before
// the import re-synced payment info. Kept apart from SalesOrderRepository
// so only the payment backfill depends on it.
type MissingPaymentInfoLister interface {
	ListMissingPaymentInfo(ctx context.Context, connectionID string, after *MissingPaymentInfoCursor, limit int) ([]SalesOrder, error)
}

// OffTotalOrders finds and locks the WooCommerce orders whose lines, with
// their VAT, do not add up to the order's total (the first import dropped
// lines it could not match). Kept apart from SalesOrderRepository so only
// the missing-line backfill depends on it.
type OffTotalOrders interface {
	// ListOffTotal lists the orders more than tolerance minor units off,
	// by id after afterID ("" from the start), at most limit. An order
	// whose connection is gone cannot be read again and is left out.
	ListOffTotal(ctx context.Context, afterID string, tolerance int64, limit int) ([]SalesOrder, error)
	// Lock holds an order for the caller's transaction, so two runs never
	// add the same lines.
	Lock(ctx context.Context, id string) error
}

// UnspreadPOSDiscount is a point-of-sale order whose till discount was
// stored but never taken off its lines (sales before the till discount
// was spread over them): its lines come to more than its total.
type UnspreadPOSDiscount struct {
	Order SalesOrder
	// Invoiced: an invoice was made from it. Posted: that invoice is in
	// the books. Either leaves the order to the shop to decide on.
	Invoiced, Posted bool
}

// UnspreadPOSDiscounts finds and locks the point-of-sale orders with a
// till discount whose lines come to more than tolerance minor units
// beyond their total. Kept apart from SalesOrderRepository so only the
// till-discount repair depends on it.
type UnspreadPOSDiscounts interface {
	// ListUnspreadPOSDiscounts lists them by id after afterID ("" from
	// the start), at most limit.
	ListUnspreadPOSDiscounts(ctx context.Context, afterID string, tolerance int64, limit int) ([]UnspreadPOSDiscount, error)
	// FindUnspreadPOSDiscount reads one of them again (after Lock); nil
	// once it no longer is one.
	FindUnspreadPOSDiscount(ctx context.Context, id string, tolerance int64) (*UnspreadPOSDiscount, error)
	// Lock holds an order for the caller's transaction, so two runs never
	// spread the same discount.
	Lock(ctx context.Context, id string) error
}

// OffTotalCheck is what an off-total order differs on.
type OffTotalCheck string

const (
	// OffTotalCheckTotal: its lines with their VAT against its total.
	OffTotalCheckTotal OffTotalCheck = "total"
	// OffTotalCheckVAT: its lines' VAT against its VAT total.
	OffTotalCheckVAT OffTotalCheck = "vat"
)

func (c OffTotalCheck) Valid() bool { return c == OffTotalCheckTotal || c == OffTotalCheckVAT }

// OrderOffTotal is an order whose lines do not add up to it.
type OrderOffTotal struct {
	ID, Number, Origin, CurrencyCode string
	OccurredAt                       time.Time
	TotalMinorUnits                  int64
	// LinesTotalMinorUnits is its lines with their VAT.
	LinesTotalMinorUnits int64
	TaxTotalMinorUnits   int64
	// LinesTaxMinorUnits is its lines' VAT.
	LinesTaxMinorUnits      int64
	DiscountTotalMinorUnits int64
}

// OffTotalOrderLister lists, for every origin, the orders whose lines
// differ from them by more than tolerance minor units, leaving out the
// ones known to stay that way: orders of nothing, WooCommerce returns
// (their refund lines, of negative quantities, are not kept: no goods and
// a negative total), and till sales from before the
// point of sale sent items without a product (PartialPOSLinesBefore)
// whose lines come to less than their total.
type OffTotalOrderLister interface {
	// ListOrdersOffTotal lists them by id after afterID ("" from the
	// start), at most limit.
	ListOrdersOffTotal(ctx context.Context, check OffTotalCheck, afterID string, tolerance int64, limit int) ([]OrderOffTotal, error)
}

// PartialPOSLinesBefore is the day the point of sale began to send items
// that have no product; its sales from before may lack those lines, while
// their totals are right.
var PartialPOSLinesBefore = time.Date(2026, 9, 12, 0, 0, 0, 0, time.UTC)

// UnlinedChargesLister finds orders whose shipping or fees were never
// lined (see oms.LegacyChargesOf): no charge line yet, and a shipping or
// fee column that is not zero, or (a WooCommerce order) a total holding
// more than its goods, VAT and shipping. Kept apart from
// SalesOrderRepository so only the charge-line backfill depends on it.
type UnlinedChargesLister interface {
	// ListUnlinedCharges lists them by id after afterID ("" from the
	// start), at most limit.
	ListUnlinedCharges(ctx context.Context, afterID string, limit int) ([]SalesOrder, error)
}
