package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// ── SalesOrderRepo ───────────────────────────────────────────────────────────

type SalesOrderRepo struct{ db *gorm.DB }

func NewSalesOrderRepo(db *gorm.DB) *SalesOrderRepo { return &SalesOrderRepo{db: db} }

func (r *SalesOrderRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("salesOrderRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *SalesOrderRepo) Create(ctx context.Context, o *omsDomain.SalesOrder) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	m := salesOrderModelFromDomain(o)
	if err := tx.Create(&m).Error; err != nil {
		return salesOrderLayoutError("Create", err)
	}
	o.ID = m.ID
	return nil
}

// TrySetStockDecremented atomically flips StockDecremented from `from` to
// `to`, conditioned on the row's current value still being `from` -- the
// DB-level guard against the double-decrement race two concurrent callers
// of UpdateSalesOrderUseCase could otherwise hit (both reading
// StockDecremented=false via FindByID before either's write lands). Returns
// false (not an error) when the row's value had already moved on -- the
// caller's job is done already, by whoever won the race.
func (r *SalesOrderRepo) TrySetStockDecremented(ctx context.Context, id string, from, to bool) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	res := tx.Model(&salesOrderModel{}).
		Where("id = ? AND stock_decremented = ?", id, from).
		Updates(map[string]any{"stock_decremented": to, "updated_at": time.Now()})
	if res.Error != nil {
		return false, fmt.Errorf("salesOrderRepo.TrySetStockDecremented: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

func (r *SalesOrderRepo) FindByID(ctx context.Context, id string) (*omsDomain.SalesOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m salesOrderModel
	if err := tx.Where("id = ?", id).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, omsDomain.ErrSalesOrderNotFound
		}
		return nil, fmt.Errorf("salesOrderRepo.FindByID: %w", err)
	}
	return toSalesOrderDomain(m), nil
}

// GetForUpdate is FindByID after locking the order's row (SELECT … FOR
// UPDATE) for the rest of the transaction. A transaction that changes an
// order's payment and its invoice locks the order first, then the invoice
// (application/invoices lockOrderAndInvoice), so two of them never wait on
// each other.
func (r *SalesOrderRepo) GetForUpdate(ctx context.Context, id string) (*omsDomain.SalesOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := tx.Raw(`SELECT id FROM sales_orders WHERE id = ? FOR UPDATE`, id).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRepo.GetForUpdate: %w", err)
	}
	if len(ids) == 0 {
		return nil, omsDomain.ErrSalesOrderNotFound
	}
	return r.FindByID(ctx, id)
}

func (r *SalesOrderRepo) FindByNumber(ctx context.Context, number string) (*omsDomain.SalesOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m salesOrderModel
	err = tx.Where("number = ?", number).First(&m).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("salesOrderRepo.FindByNumber: %w", err)
	}
	return toSalesOrderDomain(m), nil
}

// salesOrderOrderClause maps a filter's SortBy/SortDir to a safe ORDER BY
// clause via a closed switch over omsDomain.SalesOrderSortField -- never
// interpolates either value directly, so an invalid/unknown field or
// direction can't reach raw SQL. Unset/unknown SortBy defaults to
// occurred_at; unset/unknown SortDir defaults to desc (newest first).
// The order's id comes last, so rows that tie on the sort come in the
// same order every time and a page never repeats or misses one (#393).
func salesOrderOrderClause(filter omsDomain.ListSalesOrdersFilter) string {
	dir := "desc"
	if filter.SortDir == omsDomain.SortAsc {
		dir = "asc"
	}
	return salesOrderSortColumns(filter.SortBy, dir) + ", id " + dir
}

func salesOrderSortColumns(sortBy omsDomain.SalesOrderSortField, dir string) string {
	switch sortBy {
	case omsDomain.SalesOrderSortCustomer:
		return "billing_last_name " + dir + ", billing_first_name " + dir
	case omsDomain.SalesOrderSortSource:
		return salesOrderOriginSQL("sales_orders") + " " + dir
	case omsDomain.SalesOrderSortStatus:
		return "status " + dir
	case omsDomain.SalesOrderSortTotal:
		return "total_minor_units " + dir
	case omsDomain.SalesOrderSortDelivery:
		return "delivery_date " + dir + " NULLS LAST, delivery_slot_start " + dir + ", occurred_at " + dir
	default:
		return "occurred_at " + dir
	}
}

func salesOrderStatusStrings(statuses []omsDomain.SalesOrderStatus) []string {
	out := make([]string, len(statuses))
	for i, s := range statuses {
		out[i] = string(s)
	}
	return out
}

// salesOrdersMatching narrows sales_orders to the rows a
// ListSalesOrdersFilter selects -- the one place those rules live, shared
// by List and Count so a queue's count can never drift from its list.
// Limit/Offset/Sort are the caller's business.
func salesOrdersMatching(ctx context.Context, tx *gorm.DB, filter omsDomain.ListSalesOrdersFilter) *gorm.DB {
	q := ownTenant(ctx, tx.Model(&salesOrderModel{}))
	if filter.NeedsStockReview != nil {
		q = q.Where("needs_stock_review = ?", *filter.NeedsStockReview)
	}
	if filter.NeedsSKUReview != nil {
		q = q.Where("needs_sku_review = ?", *filter.NeedsSKUReview)
	}
	if len(filter.Source) > 0 {
		sources := make([]string, len(filter.Source))
		for i, s := range filter.Source {
			sources[i] = string(s)
		}
		q = q.Where(salesOrderOriginSQL("sales_orders")+" IN ?", sources)
	}
	if filter.Fulfilled != nil {
		q = q.Where("fulfilled = ?", *filter.Fulfilled)
	}
	if filter.Packed != nil {
		q = q.Where("packed = ?", *filter.Packed)
	}
	if filter.AwaitingPicking {
		q = q.Where("fulfilled = false").
			Where("status IN ?", salesOrderStatusStrings(omsDomain.PickableStatuses())).
			Where(notPOSSaleSQL("sales_orders"))
	}
	if filter.AwaitingPacking {
		// Still to ship, or shipped while its packing was open with
		// changes waiting (#337): kept until that packing is finished.
		q = q.Where("packed = false").
			Where("(status IN ? OR (status IN ? AND "+packingChangesWaitingSQL("sales_orders")+"))",
				salesOrderStatusStrings(omsDomain.PickableStatuses()), salesOrderStatusStrings(omsDomain.LeftStatuses()),
				string(omsDomain.PackingSessionStatusInProgress), string(omsDomain.PackScanActionPack)).
			Where(notPOSSaleSQL("sales_orders"))
	}
	if len(filter.Status) > 0 {
		q = q.Where("status IN ?", salesOrderStatusStrings(filter.Status))
	}
	if filter.CustomerID != nil {
		q = q.Where("customer_id = ?", *filter.CustomerID)
	}
	if filter.QuoteID != nil {
		q = q.Where("quote_id = ?", *filter.QuoteID)
	}
	if filter.RefundOpen {
		q = q.Where(openRefundSQL, string(omsDomain.RefundStateOpen))
	}
	if filter.SalesChannelID != nil {
		q = q.Where("sales_channel_id = ?", *filter.SalesChannelID)
	}
	if filter.ShipDueOnOrBefore != nil {
		q = q.Where("ship_by_date IS NOT NULL").
			Where("ship_by_date <= ?::date", filter.ShipDueOnOrBefore.Format(time.DateOnly)).
			Where("status IN ?", salesOrderStatusStrings(omsDomain.PickableStatuses())).
			Where(notPOSSaleSQL("sales_orders"))
	}
	if filter.DeliveryFrom != nil {
		q = q.Where("delivery_date >= ?::date", filter.DeliveryFrom.Format(time.DateOnly))
	}
	if filter.DeliveryTo != nil {
		q = q.Where("delivery_date <= ?::date", filter.DeliveryTo.Format(time.DateOnly))
	}
	if filter.DeliveryRun != nil {
		q = withDeliveryRun(ctx, q, *filter.DeliveryRun)
	}
	if filter.DeliveryUnscheduled {
		q = q.Where("delivery_date IS NULL")
	}
	if filter.Frozen != nil {
		q = withFrozen(q, *filter.Frozen)
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		// The same expressions as the trigram indexes
		// idx_sales_orders_number_trgm / idx_sales_orders_billing_name_trgm.
		pattern := "%" + escapeLike(s) + "%"
		q = q.Where("(immutable_unaccent(sales_orders.number) ILIKE immutable_unaccent(?) OR "+
			"immutable_unaccent(sales_orders.billing_first_name || ' ' || sales_orders.billing_last_name) ILIKE immutable_unaccent(?))", pattern, pattern)
	}
	return q
}

// openRefundSQL is "the order has a refund still to pay back", over
// sales_order_refunds_open_idx.
const openRefundSQL = `EXISTS (SELECT 1 FROM sales_order_refunds r
	WHERE r.tenant_id = sales_orders.tenant_id AND r.sales_order_id = sales_orders.id AND r.state = ?)`

// assignedSQL is "the order is given to a courier": a primary-key lookup.
const assignedSQL = `EXISTS (SELECT 1 FROM delivery_assignments da
	WHERE da.tenant_id = sales_orders.tenant_id AND da.sales_order_id = sales_orders.id%s)`

// withDeliveryRun narrows to one day's own-delivery run -- see
// omsDomain.DeliveryRunFilter. The day's candidates come from two index
// lookups (idx_sales_orders_delivery_date and
// idx_delivery_assignments_day), each order once; an order assigned for
// another day is left out, so the assignment's day wins.
func withDeliveryRun(ctx context.Context, q *gorm.DB, f omsDomain.DeliveryRunFilter) *gorm.DB {
	day := f.Date.Format(time.DateOnly)
	ownBooked, ownAssigned, args := "", "", []any{day, day}
	if id := tenant.IDFromContext(ctx); id != "" && !tenant.IsSuperAdmin(ctx) {
		ownBooked, ownAssigned = " AND so.tenant_id = ?", " AND da.tenant_id = ?"
		args = []any{day, id, day, id}
	}
	q = q.Where(`sales_orders.id IN (
		SELECT so.id FROM sales_orders so WHERE so.delivery_date = ?::date`+ownBooked+`
		UNION
		SELECT da.sales_order_id FROM delivery_assignments da WHERE da.delivery_date = ?::date`+ownAssigned+`)`, args...).
		Where("NOT "+fmt.Sprintf(assignedSQL, " AND da.delivery_date <> ?::date"), day)
	switch {
	case len(f.Status) > 0 && len(f.AssignedStatus) > 0:
		q = q.Where("(sales_orders.status IN ? OR (sales_orders.status IN ? AND "+fmt.Sprintf(assignedSQL, "")+"))",
			salesOrderStatusStrings(f.Status), salesOrderStatusStrings(f.AssignedStatus))
	case len(f.Status) > 0:
		q = q.Where("sales_orders.status IN ?", salesOrderStatusStrings(f.Status))
	case len(f.AssignedStatus) > 0:
		q = q.Where("sales_orders.status IN ? AND "+fmt.Sprintf(assignedSQL, ""), salesOrderStatusStrings(f.AssignedStatus))
	}
	return q
}

// withFrozen narrows to the orders delivered on an appointment (booked, or
// by an own-delivery method still to be booked) or to the rest.
func withFrozen(q *gorm.DB, f omsDomain.FrozenFilter) *gorm.DB {
	cond, args := "sales_orders.delivery_date IS NOT NULL", []any{}
	if len(f.OwnDeliveryMethods) > 0 {
		cond, args = "(sales_orders.delivery_date IS NOT NULL OR sales_orders.shipping_method IN ?)", []any{f.OwnDeliveryMethods}
	}
	if !f.Has {
		cond = "NOT " + cond
	}
	return q.Where(cond, args...)
}

var _ omsDomain.SalesOrderCounter = (*SalesOrderRepo)(nil)

var _ omsDomain.PackedOrderLister = (*SalesOrderRepo)(nil)

// packedOrderRef is one order's latest finished packing.
type packedOrderRef struct {
	ID        string    `gorm:"column:id"`
	PackedAt  time.Time `gorm:"column:packed_at"`
	PackedBy  string    `gorm:"column:packed_by"`
	SessionID string    `gorm:"column:session_id"`
}

// packedOrdersSQL joins each order to its latest finished packing session.
const packedOrdersSQL = `JOIN LATERAL (
	SELECT ps.id AS session_id, ps.completed_at AS packed_at, ps.completed_by AS packed_by FROM packing_sessions ps
	WHERE ps.sales_order_id = sales_orders.id AND ps.status = 'completed' AND ps.completed_at IS NOT NULL
	ORDER BY ps.completed_at DESC LIMIT 1
) packing ON TRUE`

// ListPacked -- see omsDomain.PackedOrderLister.
func (r *SalesOrderRepo) ListPacked(ctx context.Context, f omsDomain.PackedOrdersFilter, limit, offset int) ([]omsDomain.PackedOrder, int64, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	q := ownTenant(ctx, tx.Model(&salesOrderModel{})).Joins(packedOrdersSQL).
		Where("packing.packed_at >= ? AND packing.packed_at < ?", f.From, f.To)
	if f.Frozen != nil {
		q = withFrozen(q, *f.Frozen)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		pattern := "%" + s + "%"
		q = q.Where("(unaccent(sales_orders.number) ILIKE unaccent(?) OR "+
			"unaccent(sales_orders.billing_first_name || ' ' || sales_orders.billing_last_name) ILIKE unaccent(?) OR "+
			"unaccent(sales_orders.shipping_first_name || ' ' || sales_orders.shipping_last_name) ILIKE unaccent(?))", pattern, pattern, pattern)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("salesOrderRepo.ListPacked: count: %w", err)
	}
	var refs []packedOrderRef
	if err := q.Select("sales_orders.id, packing.packed_at, packing.packed_by, packing.session_id").
		Order("packing.packed_at DESC").Limit(limit).Offset(offset).Scan(&refs).Error; err != nil {
		return nil, 0, fmt.Errorf("salesOrderRepo.ListPacked: %w", err)
	}
	ids := make([]string, len(refs))
	for i, ref := range refs {
		ids[i] = ref.ID
	}
	var rows []salesOrderModel
	if len(ids) > 0 {
		if err := tx.Where("id IN ?", ids).Find(&rows).Error; err != nil {
			return nil, 0, fmt.Errorf("salesOrderRepo.ListPacked: orders: %w", err)
		}
	}
	byID := make(map[string]salesOrderModel, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	out := make([]omsDomain.PackedOrder, 0, len(refs))
	for _, ref := range refs {
		row, ok := byID[ref.ID]
		if !ok {
			continue
		}
		out = append(out, omsDomain.PackedOrder{Order: *toSalesOrderDomain(row), PackedAt: ref.PackedAt, PackedBy: ref.PackedBy, SessionID: ref.SessionID})
	}
	return out, total, nil
}

// Count is List's total without loading any rows -- see
// omsDomain.SalesOrderCounter.
func (r *SalesOrderRepo) Count(ctx context.Context, filter omsDomain.ListSalesOrdersFilter) (int64, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var total int64
	if err := salesOrdersMatching(ctx, tx, filter).Count(&total).Error; err != nil {
		return 0, fmt.Errorf("salesOrderRepo.Count: %w", err)
	}
	return total, nil
}

var _ omsDomain.SalesOrderDayCounter = (*SalesOrderRepo)(nil)

// CountByDeliveryDay -- see omsDomain.SalesOrderDayCounter.
func (r *SalesOrderRepo) CountByDeliveryDay(ctx context.Context, filter omsDomain.ListSalesOrdersFilter) ([]omsDomain.DeliveryDayCount, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Day   *time.Time `gorm:"column:day"`
		Count int64      `gorm:"column:count"`
	}
	if err := salesOrdersMatching(ctx, tx, filter).
		Select("delivery_date AS day, COUNT(*) AS count").
		Group("delivery_date").Order("delivery_date ASC NULLS LAST").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRepo.CountByDeliveryDay: %w", err)
	}
	out := make([]omsDomain.DeliveryDayCount, len(rows))
	for i, row := range rows {
		out[i] = omsDomain.DeliveryDayCount{Date: row.Day, Count: row.Count}
	}
	return out, nil
}

func (r *SalesOrderRepo) List(ctx context.Context, filter omsDomain.ListSalesOrdersFilter) ([]omsDomain.SalesOrder, int64, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	q := salesOrdersMatching(ctx, tx, filter)

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("salesOrderRepo.List: count: %w", err)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 200
	}
	var rows []salesOrderModel
	if err := q.Order(salesOrderOrderClause(filter)).Limit(limit).Offset(filter.Offset).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("salesOrderRepo.List: %w", err)
	}
	out := make([]omsDomain.SalesOrder, len(rows))
	for i, row := range rows {
		out[i] = *toSalesOrderDomain(row)
	}
	return out, total, nil
}

var _ omsDomain.MissingPaymentInfoLister = (*SalesOrderRepo)(nil)

func (r *SalesOrderRepo) ListMissingPaymentInfo(ctx context.Context, connectionID string, after *omsDomain.MissingPaymentInfoCursor, limit int) ([]omsDomain.SalesOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := tx.Model(&salesOrderModel{}).
		Where(fromConnectionSQL("sales_orders"), connectionID).
		Where("transaction_id = '' AND date_paid IS NULL").
		Where("status IN ?", salesOrderStatusStrings(omsDomain.PaymentRecordExpectedStatuses()))
	if after != nil {
		q = q.Where("(occurred_at, id) < (?, ?)", after.OccurredAt, after.ID)
	}
	var rows []salesOrderModel
	if err := q.Order("occurred_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRepo.ListMissingPaymentInfo: %w", err)
	}
	out := make([]omsDomain.SalesOrder, len(rows))
	for i, row := range rows {
		out[i] = *toSalesOrderDomain(row)
	}
	return out, nil
}

func (r *SalesOrderRepo) ListByConnection(ctx context.Context, connectionID string) ([]omsDomain.SalesOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderModel
	if err := tx.Where(fromConnectionSQL("sales_orders"), connectionID).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRepo.ListByConnection: %w", err)
	}
	out := make([]omsDomain.SalesOrder, len(rows))
	for i, row := range rows {
		out[i] = *toSalesOrderDomain(row)
	}
	return out, nil
}

func (r *SalesOrderRepo) Search(ctx context.Context, query string, limit int) ([]omsDomain.SalesOrder, error) {
	if query == "" {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	pattern := "%" + query + "%"
	var rows []salesOrderModel
	err = ownTenant(ctx, tx).Where(
		"unaccent(number) ILIKE unaccent(?) OR "+
			"similarity(immutable_unaccent(number), immutable_unaccent(?)) > ? OR "+
			"unaccent(billing_first_name || ' ' || billing_last_name) ILIKE unaccent(?) OR "+
			"similarity(immutable_unaccent(billing_first_name || ' ' || billing_last_name), immutable_unaccent(?)) > ? OR "+
			"billing_email ILIKE ?",
		pattern, query, fuzzySearchSimilarityThreshold,
		pattern, query, fuzzySearchSimilarityThreshold,
		pattern,
	).Clauses(clause.OrderBy{
		Expression: clause.Expr{
			SQL: "GREATEST(" +
				"similarity(immutable_unaccent(number), immutable_unaccent(?)), " +
				"similarity(immutable_unaccent(billing_first_name || ' ' || billing_last_name), immutable_unaccent(?))" +
				") DESC, occurred_at desc",
			Vars: []interface{}{query, query},
		},
	}).Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("salesOrderRepo.Search: %w", err)
	}
	out := make([]omsDomain.SalesOrder, len(rows))
	for i, row := range rows {
		out[i] = *toSalesOrderDomain(row)
	}
	return out, nil
}

func (r *SalesOrderRepo) Update(ctx context.Context, id string, fields map[string]any) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&salesOrderModel{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return salesOrderLayoutError("Update", res.Error)
	}
	if res.RowsAffected == 0 {
		return omsDomain.ErrSalesOrderNotFound
	}
	return nil
}

func (r *SalesOrderRepo) Delete(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Where("id = ?", id).Delete(&salesOrderModel{})
	if res.Error != nil {
		return fmt.Errorf("salesOrderRepo.Delete: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return omsDomain.ErrSalesOrderNotFound
	}
	return nil
}

// salesOrderLayoutError reads a refused layout pick.
func salesOrderLayoutError(op string, err error) error {
	if e := layoutPickError("sales_orders", err); e != nil {
		return e
	}
	if e := senderPickError("sales_orders", err); e != nil {
		return e
	}
	return fmt.Errorf("salesOrderRepo.%s: %w", op, err)
}

// offTotalSQL: a Woo order that can be read again whose lines with their
// VAT are more than ? off its total.
const offTotalSQL = `EXISTS (SELECT 1 FROM sales_order_origins soo WHERE soo.sales_order_id = sales_orders.id
		AND soo.origin = 'woocommerce' AND soo.connection_id IS NOT NULL AND soo.external_order_id <> '')
	AND abs(sales_orders.total_minor_units
		- (SELECT coalesce(sum(CASE WHEN l.total_includes_tax THEN l.total_minor_units ELSE l.total_minor_units + l.total_tax_minor_units END), 0)
			FROM sales_order_line_items l WHERE l.sales_order_id = sales_orders.id)) > ?`

func (r *SalesOrderRepo) ListOffTotal(ctx context.Context, afterID string, tolerance int64, limit int) ([]omsDomain.SalesOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := ownTenant(ctx, tx.Model(&salesOrderModel{})).Where(offTotalSQL, tolerance)
	if afterID != "" {
		q = q.Where("sales_orders.id > ?", afterID)
	}
	var rows []salesOrderModel
	if err := q.Order("sales_orders.id").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRepo.ListOffTotal: %w", err)
	}
	out := make([]omsDomain.SalesOrder, len(rows))
	for i, row := range rows {
		out[i] = *toSalesOrderDomain(row)
	}
	return out, nil
}

func (r *SalesOrderRepo) Lock(ctx context.Context, id string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var locked string
	if err := tx.Raw("SELECT id FROM sales_orders WHERE id = ? FOR UPDATE", id).Scan(&locked).Error; err != nil {
		return fmt.Errorf("salesOrderRepo.Lock: %w", err)
	}
	if locked == "" {
		return omsDomain.ErrSalesOrderNotFound
	}
	return nil
}

// unlinedChargesSQL: an order with no charge line (the partial charges
// index) that has a shipping or fee amount, or a Woo order whose total
// holds more than its goods, VAT and shipping (fees never kept), beyond
// cent rounding.
const unlinedChargesSQL = `NOT EXISTS (SELECT 1 FROM sales_order_line_items c
		WHERE c.sales_order_id = sales_orders.id AND c.kind IN ('shipping', 'fee'))
	AND (sales_orders.shipping_total_minor_units <> 0 OR sales_orders.fee_total_minor_units <> 0
		OR (EXISTS (SELECT 1 FROM sales_order_origins soo WHERE soo.sales_order_id = sales_orders.id AND soo.origin = 'woocommerce')
			AND abs(sales_orders.total_minor_units - sales_orders.tax_total_minor_units - sales_orders.shipping_total_minor_units
				- (SELECT coalesce(sum(CASE WHEN g.total_includes_tax THEN g.total_minor_units - g.total_tax_minor_units ELSE g.total_minor_units END), 0)
					FROM sales_order_line_items g WHERE g.sales_order_id = sales_orders.id)) > 2))`

func (r *SalesOrderRepo) ListUnlinedCharges(ctx context.Context, afterID string, limit int) ([]omsDomain.SalesOrder, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := ownTenant(ctx, tx.Model(&salesOrderModel{})).Where(unlinedChargesSQL)
	if afterID != "" {
		q = q.Where("sales_orders.id > ?", afterID)
	}
	var rows []salesOrderModel
	if err := q.Order("sales_orders.id").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRepo.ListUnlinedCharges: %w", err)
	}
	out := make([]omsDomain.SalesOrder, len(rows))
	for i, row := range rows {
		out[i] = *toSalesOrderDomain(row)
	}
	return out, nil
}
