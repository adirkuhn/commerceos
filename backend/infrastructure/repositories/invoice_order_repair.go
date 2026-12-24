package repositories

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/invoices"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// OrderInvoices pages through the issued invoices made here from a sales
// order -- not recorded from elsewhere, not credit notes, not brought in
// by the bookkeeping import -- in id order after after, at most limit,
// each with its order's number, currency, total and lines (application/
// invoices.RepairOrderTotals).
func (r *InvoiceRepo) OrderInvoices(ctx context.Context, after string, limit int) ([]invoices.OrderInvoice, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var heads []struct {
		ID, OrderNumber, OrderCurrency string
		OrderTotal                     int64
	}
	where := ""
	args := []any{}
	if after != "" {
		where, args = " AND i.id > ?", append(args, after)
	}
	args = append(args, limit)
	if err := tx.Raw(`SELECT i.id, o.number AS order_number, o.currency_code AS order_currency, o.total_minor_units AS order_total
		FROM invoices i JOIN sales_orders o ON o.id = i.sales_order_id
		WHERE i.status = 'issued' AND NOT i.external AND i.credits_invoice_id IS NULL`+where+`
		  AND NOT EXISTS (SELECT 1 FROM `+ImportLinksTable+` l
		      WHERE l.tenant_id = i.tenant_id AND l.kind IN `+importSaleKinds+` AND l.target_id = i.id::text)
		ORDER BY i.id LIMIT ?`, args...).Scan(&heads).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.OrderInvoices: %w", err)
	}
	if len(heads) == 0 {
		return []invoices.OrderInvoice{}, nil
	}
	ids := make([]string, len(heads))
	for i, h := range heads {
		ids[i] = h.ID
	}
	var rows []invoiceModel
	if err := tx.Where("id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.OrderInvoices: %w", err)
	}
	list, err := r.withLines(tx, rows)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]invoices.Invoice, len(list))
	for _, inv := range list {
		byID[inv.ID] = inv
	}
	orderIDs := make([]string, 0, len(list))
	for _, inv := range list {
		if inv.SalesOrderID != nil {
			orderIDs = append(orderIDs, *inv.SalesOrderID)
		}
	}
	// The page's order lines in one read, each order's in the order
	// SalesOrderLineItemRepo.ListAllBySalesOrder gives them.
	var lineRows []salesOrderLineItemModel
	if err := tx.Where("sales_order_id IN ?", orderIDs).
		Order("sales_order_id, kind IN ('shipping', 'fee') ASC, created_at ASC").Find(&lineRows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.OrderInvoices: %w", err)
	}
	lines := map[string][]omsDomain.SalesOrderLineItem{}
	for _, li := range toSalesOrderLineItemsDomain(lineRows) {
		lines[li.SalesOrderID] = append(lines[li.SalesOrderID], li)
	}
	// The refunds recorded after each invoice was issued: a credit
	// note's, not in its lines (#295).
	var afterRows []salesOrderRefundModel
	if err := tx.Where("sales_order_id IN ? AND after_invoice_issued", orderIDs).Order("created_at, id").Find(&afterRows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.OrderInvoices refunds: %w", err)
	}
	refundsAfter := map[string]omsDomain.SalesOrderRefunds{}
	for _, m := range afterRows {
		refundsAfter[m.SalesOrderID] = append(refundsAfter[m.SalesOrderID], m.toDomain())
	}
	out := make([]invoices.OrderInvoice, 0, len(heads))
	for _, h := range heads {
		inv := byID[h.ID]
		oi := invoices.OrderInvoice{Invoice: inv, OrderNumber: h.OrderNumber, OrderCurrency: h.OrderCurrency, OrderTotalMinor: h.OrderTotal}
		if inv.SalesOrderID != nil {
			oi.OrderLines, oi.RefundsAfterIssue = lines[*inv.SalesOrderID], refundsAfter[*inv.SalesOrderID]
		}
		out = append(out, oi)
	}
	return out, nil
}

// UnlinkOrder lets an invoice go of the order it was made from, so
// another invoice can be the order's (an order has one).
func (r *InvoiceRepo) UnlinkOrder(ctx context.Context, invoiceID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Exec(`UPDATE invoices SET sales_order_id = NULL WHERE id = ?`, invoiceID).Error; err != nil {
		return fmt.Errorf("invoiceRepo.UnlinkOrder: %w", err)
	}
	return nil
}

// MovePayments moves every payment of invoice fromID onto toID, with its
// bank match; it returns how many moved.
func (r *InvoiceRepo) MovePayments(ctx context.Context, fromID, toID string) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	res := tx.Exec(`UPDATE invoice_payments SET invoice_id = ? WHERE invoice_id = ?`, toID, fromID)
	if res.Error != nil {
		return 0, fmt.Errorf("invoiceRepo.MovePayments: %w", res.Error)
	}
	// The order refunds recorded on it go with its payments (#295).
	if err := tx.Exec(`UPDATE sales_order_refunds SET invoice_id = ? WHERE invoice_id = ?`, toID, fromID).Error; err != nil {
		return 0, fmt.Errorf("invoiceRepo.MovePayments refunds: %w", err)
	}
	return int(res.RowsAffected), nil
}
