package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
)

// OrderKeys are the order's number and its id where it came from.
func (r *InvoiceRepo) OrderKeys(ctx context.Context, salesOrderID string) (string, string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", "", err
	}
	var row struct {
		Number          string
		ExternalOrderID string
	}
	if err := tx.Raw(`SELECT number, external_order_id FROM sales_orders WHERE id = ?`, salesOrderID).Scan(&row).Error; err != nil {
		return "", "", fmt.Errorf("invoiceRepo.OrderKeys: %w", err)
	}
	return row.Number, row.ExternalOrderID, nil
}

// UnlinkedExternalByReference lists up to limit external invoices that
// invoice no order and whose reference is one of refs (an index scan on
// invoices_unlinked_reference_idx).
func (r *InvoiceRepo) UnlinkedExternalByReference(ctx context.Context, refs []string, limit int) ([]invoices.Invoice, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []invoiceModel
	if err := tx.Where("external AND sales_order_id IS NULL AND reference IN ?", refs).Order("issue_date DESC, id").
		Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.UnlinkedExternalByReference: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return r.withLines(tx, rows)
}

// LinkOrder makes the external invoice the order's; false when the
// invoice invoices an order already, or the order has an invoice.
func (r *InvoiceRepo) LinkOrder(ctx context.Context, invoiceID, salesOrderID string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	var linked bool
	err = tx.Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`UPDATE invoices SET sales_order_id = ? WHERE id = ? AND external AND sales_order_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM invoices o WHERE o.tenant_id = invoices.tenant_id AND o.sales_order_id = ?)`,
			salesOrderID, invoiceID, salesOrderID)
		if res.Error != nil {
			return res.Error
		}
		linked = res.RowsAffected == 1
		return nil
	})
	if err != nil {
		if errors.Is(invoiceConstraintError("update", err), invoices.ErrOrderAlreadyInvoiced) {
			return false, nil
		}
		return false, fmt.Errorf("invoiceRepo.LinkOrder: %w", err)
	}
	return linked, nil
}

// OrdersByKeys finds the orders whose number or id where they came from
// is one of keys, with the invoice each has: two index scans
// (sales_orders_number_idx, sales_orders_external_order_idx)
// for a whole batch of keys.
func (r *InvoiceRepo) OrdersByKeys(ctx context.Context, keys []string) ([]invoices.OrderKeyMatch, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Key       string
		OrderID   string
		InvoiceID *string
	}
	if err := tx.Raw(`WITH found AS (
			SELECT o.number AS key, o.id FROM sales_orders o WHERE o.number IN ?
			UNION
			SELECT o.external_order_id AS key, o.id FROM sales_orders o WHERE o.external_order_id IN ?)
		SELECT f.key, f.id AS order_id, i.id AS invoice_id FROM found f
		LEFT JOIN invoices i ON i.sales_order_id = f.id
		ORDER BY f.key, f.id`, keys, keys).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("invoiceRepo.OrdersByKeys: %w", err)
	}
	out := make([]invoices.OrderKeyMatch, len(rows))
	for i, m := range rows {
		out[i] = invoices.OrderKeyMatch{Key: m.Key, OrderID: m.OrderID}
		if m.InvoiceID != nil {
			out[i].InvoiceID = *m.InvoiceID
		}
	}
	return out, nil
}
