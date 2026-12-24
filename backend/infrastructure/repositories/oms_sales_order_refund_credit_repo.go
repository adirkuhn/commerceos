package repositories

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// The refunds' credit note links (#295): a refund recorded after its
// order's invoice was issued names that invoice and the credit note made
// for it.

var _ omsDomain.SalesOrderRefundCredits = (*SalesOrderRefundRepo)(nil)

func (r *SalesOrderRefundRepo) LockByID(ctx context.Context, refundID string) (*omsDomain.SalesOrderRefund, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m salesOrderRefundModel
	err = ownTenant(ctx, tx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", refundID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, omsDomain.ErrSalesOrderRefundNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.LockByID: %w", err)
	}
	out := m.toDomain()
	return &out, nil
}

func (r *SalesOrderRefundRepo) LinkCreditNote(ctx context.Context, refundID, invoiceID string, creditNoteID *string) (bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	// Only the refund's own order's invoice, so of its own shop, and only
	// a credit note of that invoice (the foreign keys hold the shop too).
	res := tx.Exec(`UPDATE sales_order_refunds sr
		SET invoice_id = i.id, credit_note_id = @note, after_invoice_issued = true
		FROM invoices i
		WHERE sr.id = @refund AND sr.credit_note_id IS NULL
		  AND (sr.invoice_id IS NULL OR sr.invoice_id = i.id)
		  AND i.id = @invoice AND i.tenant_id = sr.tenant_id AND i.sales_order_id = sr.sales_order_id
		  AND (CAST(@note AS uuid) IS NULL OR EXISTS (SELECT 1 FROM invoices c
		      WHERE c.id = CAST(@note AS uuid) AND c.tenant_id = sr.tenant_id AND c.credits_invoice_id = i.id))`,
		map[string]any{"refund": refundID, "invoice": invoiceID, "note": creditNoteID})
	if res.Error != nil {
		return false, fmt.Errorf("salesOrderRefundRepo.LinkCreditNote: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

func (r *SalesOrderRefundRepo) UnlinkCreditNote(ctx context.Context, creditNoteID string) (omsDomain.SalesOrderRefunds, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []salesOrderRefundModel
	if err := tx.Raw(`UPDATE sales_order_refunds SET credit_note_id = NULL WHERE credit_note_id = ? RETURNING *`, creditNoteID).
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("salesOrderRefundRepo.UnlinkCreditNote: %w", err)
	}
	out := make(omsDomain.SalesOrderRefunds, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, nil
}

func (r *SalesOrderRefundRepo) DraftCreditNoteOf(ctx context.Context, invoiceID string) (string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return "", err
	}
	var ids []string
	if err := tx.Raw(`SELECT c.id FROM sales_order_refunds sr
		JOIN invoices c ON c.id = sr.credit_note_id AND c.tenant_id = sr.tenant_id
		WHERE sr.invoice_id = ? AND c.status = 'draft' AND c.credits_invoice_id = sr.invoice_id
		ORDER BY c.created_at DESC, c.id DESC LIMIT 1`, invoiceID).Scan(&ids).Error; err != nil {
		return "", fmt.Errorf("salesOrderRefundRepo.DraftCreditNoteOf: %w", err)
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}
