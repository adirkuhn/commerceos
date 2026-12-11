package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/posting"
	"github.com/adirkuhn/commerceos/domain/stockbooks"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// StockBooksRepo keeps whether a shop keeps stock in the books and reads
// stock at cost for the journal. Every call runs in the caller's tenant
// transaction.
type StockBooksRepo struct{ db *gorm.DB }

func NewStockBooksRepo(db *gorm.DB) *StockBooksRepo { return &StockBooksRepo{db: db} }

func (r *StockBooksRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("stockBooksRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func stockErr(op string, err error) error { return fmt.Errorf("stockBooksRepo.%s: %w", op, err) }

func (r *StockBooksRepo) From(ctx context.Context) (*time.Time, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var row dayRow
	// Stock is not in the books before the books start.
	if err := tx.Raw("SELECT CASE WHEN stock_from IS NOT NULL THEN GREATEST(stock_from, books_from) END AS d FROM bookkeeping_settings").Scan(&row).Error; err != nil {
		return nil, stockErr("From", err)
	}
	if row.D == nil {
		return nil, nil
	}
	d := time.Date(row.D.Year(), row.D.Month(), row.D.Day(), 0, 0, 0, 0, time.UTC)
	return &d, nil
}

func (r *StockBooksRepo) SetFrom(ctx context.Context, from *time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var v any
	if from != nil {
		v = from.Format(time.DateOnly)
	}
	if err := tx.Exec(`INSERT INTO bookkeeping_settings (tenant_id, stock_from) VALUES (?, ?::date)
		ON CONFLICT (tenant_id) DO UPDATE SET stock_from = EXCLUDED.stock_from`, tenant.IDFromContext(ctx), v).Error; err != nil {
		return stockErr("SetFrom", err)
	}
	return nil
}

func (r *StockBooksRepo) AssignRoles(ctx context.Context, roles map[ledger.Role]string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	for role, id := range roles {
		if err := tx.Exec("UPDATE ledger_accounts SET role = '' WHERE role = ? AND id <> ?", string(role), id).Error; err != nil {
			return stockErr("AssignRoles", err)
		}
		res := tx.Exec("UPDATE ledger_accounts SET role = ? WHERE id = ?", string(role), id)
		if res.Error != nil {
			return stockErr("AssignRoles", res.Error)
		}
		if res.RowsAffected == 0 {
			return ledger.ErrStockAccountUnknown
		}
	}
	return nil
}

// unitCost is what one unit of movement m (with batch b) is worth: a
// purchase order receipt at its landed cost, a sale (or the restock of
// one) at what the sale cost, anything else at the SKU's cost price that
// day -- or, with no cost price history, its cost price when known.
const unitCost = `COALESCE(
	CASE WHEN m.type = 'receipt' AND b.purchase_order_line_item_id IS NOT NULL THEN b.landed_cost_minor_units END,
	(SELECT li.cost_at_sale_minor_units FROM sales_order_line_item_stock_movements l
		JOIN sales_order_line_items li ON li.id = l.sales_order_line_item_id
		WHERE l.stock_movement_id = COALESCE(m.reverses_movement_id, m.id) AND li.cost_at_sale_minor_units IS NOT NULL LIMIT 1),
	(SELECT h.cost_price_minor_units FROM sku_cost_price_history h
		WHERE h.sku_id = m.sku_id AND h.occurred_on <= (m.occurred_at AT TIME ZONE 'UTC')::date ORDER BY h.occurred_on DESC LIMIT 1),
	(SELECT s.cost_price_minor_units FROM skus s WHERE s.id = m.sku_id AND s.cost_price_source <> 'unknown'))`

type movementRow struct {
	Type      string
	Delta     int64
	Restock   bool
	POReceipt bool
	UnitCost  *int64
}

func (r *StockBooksRepo) Movements(ctx context.Context, day time.Time) ([]posting.Movement, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	var rows []movementRow
	if err := tx.Raw(`SELECT m.type, m.quantity_delta AS delta, m.reverses_movement_id IS NOT NULL AS restock,
			(m.type = 'receipt' AND b.purchase_order_line_item_id IS NOT NULL) AS po_receipt, `+unitCost+` AS unit_cost
		FROM stock_movements m LEFT JOIN batches b ON b.id = m.batch_id
		WHERE m.occurred_at >= ? AND m.occurred_at < ? AND m.type NOT IN ('transfer_in', 'transfer_out')
		ORDER BY m.occurred_at, m.id`, from, from.AddDate(0, 0, 1)).Scan(&rows).Error; err != nil {
		return nil, stockErr("Movements", err)
	}
	out := make([]posting.Movement, len(rows))
	for i, row := range rows {
		kind := posting.MovedOther
		switch {
		case row.Restock:
			kind = posting.MovedRestocked
		case row.Type == "sale":
			kind = posting.MovedSold
		case row.POReceipt:
			kind = posting.MovedReceived
		}
		out[i] = posting.Movement{Kind: kind, Known: row.UnitCost != nil}
		if row.UnitCost != nil {
			out[i].Value = row.Delta * *row.UnitCost
		}
	}
	return out, nil
}

type receiptRow struct {
	Value    *int64
	Invoices int
}

func (r *StockBooksRepo) Receipt(ctx context.Context, receivingRecordID string, since time.Time) (int64, bool, bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, false, false, err
	}
	var row receiptRow
	if err := tx.Raw(`SELECT
			(SELECT sum(m.quantity_delta * `+unitCost+`)
				FROM stock_movements m JOIN batches b ON b.id = m.batch_id
				JOIN purchase_order_line_items pl ON pl.id = b.purchase_order_line_item_id
				WHERE pl.purchase_order_id = rr.purchase_order_id AND m.type = 'receipt' AND m.occurred_at >= ?
				AND NOT EXISTS (SELECT 1 FROM incoming_documents o WHERE o.booking_id = m.booking_id)) AS value,
			(SELECT count(*) FROM incoming_documents d JOIN receiving_records x ON x.id = d.receiving_record_id
				WHERE x.purchase_order_id = rr.purchase_order_id AND d.booking_id IS NULL) AS invoices
		FROM receiving_records rr WHERE rr.id = ?`, since, receivingRecordID).Scan(&row).Error; err != nil {
		return 0, false, false, stockErr("Receipt", err)
	}
	if row.Value == nil {
		return 0, false, false, nil
	}
	return *row.Value, true, row.Invoices <= 1, nil
}

type deliveryReceiptRow struct {
	Value *int64
	First bool
}

// DeliveryReceipt is what one delivery's purchase order goods were
// received at from since on, and whether documentID is the first booked
// invoice naming that delivery (by document date, then when it was added).
func (r *StockBooksRepo) DeliveryReceipt(ctx context.Context, deliveryID, documentID string, since time.Time) (int64, bool, bool, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, false, false, err
	}
	var row deliveryReceiptRow
	if err := tx.Raw(`SELECT
			(SELECT sum(m.quantity_delta * `+unitCost+`)
				FROM stock_movements m JOIN batches b ON b.id = m.batch_id
				JOIN purchase_order_line_items pl ON pl.id = b.purchase_order_line_item_id
				WHERE m.booking_id = ? AND m.type = 'receipt' AND m.occurred_at >= ?) AS value,
			NOT EXISTS (SELECT 1 FROM incoming_documents o JOIN incoming_documents d ON d.id = ?
				WHERE o.booking_id = ? AND o.status = 'booked' AND o.id <> d.id
				AND (COALESCE(o.document_date, o.created_at::date), o.created_at, o.id) < (COALESCE(d.document_date, d.created_at::date), d.created_at, d.id)) AS first`,
		deliveryID, since, documentID, deliveryID).Scan(&row).Error; err != nil {
		return 0, false, false, stockErr("DeliveryReceipt", err)
	}
	if row.Value == nil {
		return 0, false, false, nil
	}
	return *row.Value, true, row.First, nil
}

type onHandRow struct {
	SKUID    string `gorm:"column:sku_id"`
	SKUCode  string
	Name     string
	Quantity int64
	UnitCost *int64
}

func (r *StockBooksRepo) OnHand(ctx context.Context, asOf time.Time) ([]stockbooks.Row, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	end := time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	var rows []onHandRow
	if err := tx.Raw(`SELECT q.sku_id, s.sku_code, COALESCE(p.name, '') || CASE WHEN v.name <> '' AND v.name <> p.name THEN ' - ' || v.name ELSE '' END AS name,
			q.quantity,
			COALESCE((SELECT h.cost_price_minor_units FROM sku_cost_price_history h
				WHERE h.sku_id = q.sku_id AND h.occurred_on < ?::date ORDER BY h.occurred_on DESC LIMIT 1),
				CASE WHEN s.cost_price_source <> 'unknown' THEN s.cost_price_minor_units END) AS unit_cost
		FROM (SELECT m.sku_id, sum(m.quantity_delta) AS quantity FROM stock_movements m
			WHERE m.occurred_at < ? GROUP BY m.sku_id) q
		JOIN skus s ON s.id = q.sku_id
		LEFT JOIN variants v ON v.id = s.variant_id
		LEFT JOIN products p ON p.id = v.product_id
		WHERE q.quantity <> 0
		ORDER BY s.sku_code, q.sku_id`, end.Format(time.DateOnly), end).Scan(&rows).Error; err != nil {
		return nil, stockErr("OnHand", err)
	}
	out := make([]stockbooks.Row, len(rows))
	for i, row := range rows {
		out[i] = stockbooks.Row{SKUID: row.SKUID, SKUCode: row.SKUCode, Name: row.Name, Quantity: row.Quantity, UnitCost: row.UnitCost}
	}
	return out, nil
}

func (r *StockBooksRepo) Balance(ctx context.Context, accountID string, asOf time.Time) (int64, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	var sum int64
	if err := tx.Raw(`SELECT COALESCE(sum(l.amount_minor), 0) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE l.ledger_account_id = ? AND e.entry_date <= ?::date`, accountID, asOf.Format(time.DateOnly)).Scan(&sum).Error; err != nil {
		return 0, stockErr("Balance", err)
	}
	return sum, nil
}
