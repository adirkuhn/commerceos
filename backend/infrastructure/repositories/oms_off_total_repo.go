package repositories

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// orderLinesSQL adds up one order's lines (the line index on
// sales_order_id): with their VAT, their VAT, and whether it has goods.
const orderLinesSQL = `CROSS JOIN LATERAL (SELECT
		coalesce(sum(CASE WHEN l.total_includes_tax THEN l.total_minor_units ELSE l.total_minor_units + l.total_tax_minor_units END), 0) AS lines_total,
		coalesce(sum(l.total_tax_minor_units), 0) AS lines_tax,
		coalesce(bool_or(l.kind NOT IN ('shipping', 'fee')), false) AS has_goods
	FROM sales_order_line_items l WHERE l.sales_order_id = sales_orders.id) ol`

// invoicedSQL / postedSQL: an invoice was made from the order (the
// invoices (tenant_id, sales_order_id) index), and that invoice is in the
// books (journal_entries' source index).
const (
	invoicedSQL = `EXISTS (SELECT 1 FROM invoices i WHERE i.tenant_id = sales_orders.tenant_id AND i.sales_order_id = sales_orders.id)`
	postedSQL   = `EXISTS (SELECT 1 FROM invoices i JOIN journal_entries je ON je.tenant_id = i.tenant_id
		AND je.source_type = 'sales_invoice' AND je.source_id = i.id
		WHERE i.tenant_id = sales_orders.tenant_id AND i.sales_order_id = sales_orders.id)`
)

// unspreadPOSDiscountSQL: a till sale with a discount whose lines come to
// more than ? beyond its total.
const unspreadPOSDiscountSQL = `soo.origin = 'pos' AND sales_orders.discount_total_minor_units > 0
	AND ol.lines_total - sales_orders.total_minor_units > ?`

type unspreadPOSDiscountRow struct {
	ID       string `gorm:"column:id"`
	Invoiced bool   `gorm:"column:invoiced"`
	Posted   bool   `gorm:"column:posted"`
}

func (r *SalesOrderRepo) unspreadPOSDiscounts(ctx context.Context, tolerance int64, scope func(*gorm.DB) *gorm.DB, limit int) ([]omsDomain.UnspreadPOSDiscount, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := ownTenant(ctx, tx.Model(&salesOrderModel{})).
		Select("sales_orders.id, "+invoicedSQL+" AS invoiced, "+postedSQL+" AS posted").
		Joins("JOIN sales_order_origins soo ON soo.sales_order_id = sales_orders.id").
		Joins(orderLinesSQL).
		Where(unspreadPOSDiscountSQL, tolerance)
	var rows []unspreadPOSDiscountRow
	if err := scope(q).Order("sales_orders.id").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	var models []salesOrderModel
	if err := tx.Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]salesOrderModel, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}
	out := make([]omsDomain.UnspreadPOSDiscount, 0, len(rows))
	for _, row := range rows {
		if m, ok := byID[row.ID]; ok {
			out = append(out, omsDomain.UnspreadPOSDiscount{Order: *toSalesOrderDomain(m), Invoiced: row.Invoiced, Posted: row.Posted})
		}
	}
	return out, nil
}

func (r *SalesOrderRepo) ListUnspreadPOSDiscounts(ctx context.Context, afterID string, tolerance int64, limit int) ([]omsDomain.UnspreadPOSDiscount, error) {
	out, err := r.unspreadPOSDiscounts(ctx, tolerance, func(q *gorm.DB) *gorm.DB {
		if afterID != "" {
			return q.Where("sales_orders.id > ?", afterID)
		}
		return q
	}, limit)
	if err != nil {
		return nil, fmt.Errorf("salesOrderRepo.ListUnspreadPOSDiscounts: %w", err)
	}
	return out, nil
}

func (r *SalesOrderRepo) FindUnspreadPOSDiscount(ctx context.Context, id string, tolerance int64) (*omsDomain.UnspreadPOSDiscount, error) {
	out, err := r.unspreadPOSDiscounts(ctx, tolerance, func(q *gorm.DB) *gorm.DB { return q.Where("sales_orders.id = ?", id) }, 1)
	if err != nil {
		return nil, fmt.Errorf("salesOrderRepo.FindUnspreadPOSDiscount: %w", err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out[0], nil
}

// offTotalChecks: what an order differs on beyond ?. offTotalKeptSQL
// leaves out the orders known to stay off (see
// omsDomain.OffTotalOrderLister): a WooCommerce return keeps none of its
// refund lines (the import drops negative quantities), so it has no goods
// and a negative total.
var offTotalChecks = map[omsDomain.OffTotalCheck]string{
	omsDomain.OffTotalCheckTotal: `abs(sales_orders.total_minor_units - ol.lines_total) > ?`,
	omsDomain.OffTotalCheckVAT:   `abs(sales_orders.tax_total_minor_units - ol.lines_tax) > ?`,
}

const offTotalKeptSQL = `sales_orders.total_minor_units <> 0
	AND NOT (soo.origin IS NOT DISTINCT FROM 'woocommerce' AND sales_orders.total_minor_units < 0 AND NOT ol.has_goods)
	AND NOT (soo.origin IS NOT DISTINCT FROM 'pos' AND sales_orders.occurred_at < ? AND ol.lines_total < sales_orders.total_minor_units)`

type orderOffTotalRow struct {
	ID                      string    `gorm:"column:id"`
	Number                  string    `gorm:"column:number"`
	Origin                  *string   `gorm:"column:origin"`
	CurrencyCode            string    `gorm:"column:currency_code"`
	OccurredAt              time.Time `gorm:"column:occurred_at"`
	TotalMinorUnits         int64     `gorm:"column:total_minor_units"`
	LinesTotalMinorUnits    int64     `gorm:"column:lines_total"`
	TaxTotalMinorUnits      int64     `gorm:"column:tax_total_minor_units"`
	LinesTaxMinorUnits      int64     `gorm:"column:lines_tax"`
	DiscountTotalMinorUnits int64     `gorm:"column:discount_total_minor_units"`
}

func (r *SalesOrderRepo) ListOrdersOffTotal(ctx context.Context, check omsDomain.OffTotalCheck, afterID string, tolerance int64, limit int) ([]omsDomain.OrderOffTotal, error) {
	cond, ok := offTotalChecks[check]
	if !ok {
		return nil, fmt.Errorf("salesOrderRepo.ListOrdersOffTotal: unknown check %q", check)
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	q := ownTenant(ctx, tx.Model(&salesOrderModel{})).
		Select(`sales_orders.id, sales_orders.number, soo.origin, sales_orders.currency_code, sales_orders.occurred_at,
			sales_orders.total_minor_units, ol.lines_total, sales_orders.tax_total_minor_units, ol.lines_tax,
			sales_orders.discount_total_minor_units`).
		Joins("LEFT JOIN sales_order_origins soo ON soo.sales_order_id = sales_orders.id").
		Joins(orderLinesSQL).
		Where(cond, tolerance).
		Where(offTotalKeptSQL, omsDomain.PartialPOSLinesBefore)
	if afterID != "" {
		q = q.Where("sales_orders.id > ?", afterID)
	}
	var rows []orderOffTotalRow
	if err := q.Order("sales_orders.id").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRepo.ListOrdersOffTotal: %w", err)
	}
	out := make([]omsDomain.OrderOffTotal, len(rows))
	for i, row := range rows {
		origin := ""
		if row.Origin != nil {
			origin = *row.Origin
		}
		out[i] = omsDomain.OrderOffTotal{
			ID: row.ID, Number: row.Number, Origin: origin, CurrencyCode: row.CurrencyCode, OccurredAt: row.OccurredAt,
			TotalMinorUnits: row.TotalMinorUnits, LinesTotalMinorUnits: row.LinesTotalMinorUnits,
			TaxTotalMinorUnits: row.TaxTotalMinorUnits, LinesTaxMinorUnits: row.LinesTaxMinorUnits,
			DiscountTotalMinorUnits: row.DiscountTotalMinorUnits,
		}
	}
	return out, nil
}

// ListAllBySalesOrders is every line of a batch of orders in one query, by
// order: its goods, then its charges, each in the order they were made.
func (r *SalesOrderLineItemRepo) ListAllBySalesOrders(ctx context.Context, salesOrderIDs []string) (map[string][]omsDomain.SalesOrderLineItem, error) {
	out := map[string][]omsDomain.SalesOrderLineItem{}
	if len(salesOrderIDs) == 0 {
		return out, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderLineItemModel
	if err := tx.Where("sales_order_id IN ?", salesOrderIDs).
		Order("sales_order_id, kind IN ('shipping', 'fee') ASC, created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderLineItemRepo.ListAllBySalesOrders: %w", err)
	}
	for _, l := range toSalesOrderLineItemsDomain(rows) {
		out[l.SalesOrderID] = append(out[l.SalesOrderID], l)
	}
	return out, nil
}
