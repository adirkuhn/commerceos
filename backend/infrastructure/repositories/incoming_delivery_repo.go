package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// IncomingDeliveryRepo lists a purchase order's deliveries (finished
// scanner bookings) for linking an invoice to the one it is for. Every
// call runs in the caller's tenant transaction.
type IncomingDeliveryRepo struct{ db *gorm.DB }

func NewIncomingDeliveryRepo(db *gorm.DB) *IncomingDeliveryRepo { return &IncomingDeliveryRepo{db: db} }

type deliveryRow struct {
	ID          string
	CompletedAt *time.Time
	Quantity    int64
	Value       int64
	InvoiceIDs  string
}

func (r *IncomingDeliveryRepo) ForOrder(ctx context.Context, purchaseOrderID string) ([]incoming.Delivery, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("incomingDeliveryRepo: operation called outside a transaction")
	}
	var rows []deliveryRow
	if err := tx.WithContext(ctx).Raw(`SELECT bk.id, bk.completed_at,
			COALESCE((SELECT sum(m.quantity_delta) FROM stock_movements m
				WHERE m.booking_id = bk.id AND m.type = 'receipt'), 0) AS quantity,
			COALESCE((SELECT sum(m.quantity_delta * `+unitCost+`) FROM stock_movements m
				JOIN batches b ON b.id = m.batch_id
				WHERE m.booking_id = bk.id AND m.type = 'receipt' AND b.purchase_order_line_item_id IS NOT NULL), 0) AS value,
			COALESCE((SELECT string_agg(d.id::text, ',' ORDER BY d.created_at, d.id) FROM incoming_documents d WHERE d.booking_id = bk.id), '') AS invoice_ids
		FROM bookings bk
		WHERE bk.purchase_order_id = ? AND bk.status = 'completed'
		ORDER BY bk.completed_at, bk.id`, purchaseOrderID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("incomingDeliveryRepo.ForOrder: %w", err)
	}
	out := make([]incoming.Delivery, len(rows))
	for i, row := range rows {
		out[i] = incoming.Delivery{ID: row.ID, ArrivedAt: row.CompletedAt, Quantity: row.Quantity, Value: row.Value, InvoiceIDs: splitIDs(row.InvoiceIDs)}
	}
	return out, nil
}

// BookedWithoutDelivery are the order's booked invoices that name no
// delivery, oldest first.
func (r *IncomingDeliveryRepo) BookedWithoutDelivery(ctx context.Context, purchaseOrderID string) ([]string, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("incomingDeliveryRepo: operation called outside a transaction")
	}
	var ids []string
	if err := tx.WithContext(ctx).Raw(`SELECT d.id FROM incoming_documents d
		JOIN receiving_records rr ON rr.id = d.receiving_record_id
		WHERE rr.purchase_order_id = ? AND d.status = 'booked' AND d.booking_id IS NULL
		ORDER BY d.created_at, d.id`, purchaseOrderID).Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("incomingDeliveryRepo.BookedWithoutDelivery: %w", err)
	}
	return ids, nil
}

func splitIDs(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}
