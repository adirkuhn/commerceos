package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// PastOrdersRepo lists past orders without an invoice (#326).
type PastOrdersRepo struct{}

func NewPastOrdersRepo() *PastOrdersRepo { return &PastOrdersRepo{} }

var _ invoices.PastOrderLister = (*PastOrdersRepo)(nil)

type pastOrderRow struct {
	ID              string
	Number          string
	Source          string
	PaymentMethod   string
	CurrencyCode    string
	OccurredAt      time.Time
	TotalMinorUnits int64
}

// ListUninvoiced: placed From..To (whole days, UTC), not cancelled or
// failed, no invoice linked to it. Channels and methods compare as the
// order stored them (methods case-insensitively).
func (PastOrdersRepo) ListUninvoiced(ctx context.Context, f invoices.PastOrderFilter, limit int) ([]invoices.PastOrder, bool, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, false, errors.New("pastOrdersRepo: operation called outside a transaction")
	}
	q := tx.WithContext(ctx).Table("sales_orders").
		Select("sales_orders.id, sales_orders.number, COALESCE("+salesOrderOriginSQL("sales_orders")+", '') AS source, "+
			"sales_orders.payment_method, sales_orders.currency_code, sales_orders.occurred_at, sales_orders.total_minor_units").
		Where("sales_orders.occurred_at >= ? AND sales_orders.occurred_at < ?", f.From, f.To.AddDate(0, 0, 1)).
		Where("sales_orders.status NOT IN ?", []string{"cancelled", "failed"}).
		Where("NOT EXISTS (SELECT 1 FROM invoices i WHERE i.sales_order_id = sales_orders.id)")
	if len(f.Sources) > 0 {
		q = q.Where(salesOrderOriginSQL("sales_orders")+" IN ?", f.Sources)
	}
	if len(f.PaymentMethods) > 0 {
		methods := make([]string, len(f.PaymentMethods))
		for i, m := range f.PaymentMethods {
			methods[i] = strings.ToLower(strings.TrimSpace(m))
		}
		q = q.Where("LOWER(sales_orders.payment_method) IN ?", methods)
	}
	var rows []pastOrderRow
	if err := q.Order("sales_orders.occurred_at, sales_orders.id").Limit(limit + 1).Scan(&rows).Error; err != nil {
		return nil, false, fmt.Errorf("pastOrdersRepo.ListUninvoiced: %w", err)
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	out := make([]invoices.PastOrder, len(rows))
	for i, r := range rows {
		out[i] = invoices.PastOrder{SalesOrderID: r.ID, Number: r.Number, Source: r.Source, PaymentMethod: r.PaymentMethod,
			Currency: r.CurrencyCode, OccurredAt: r.OccurredAt, TotalMinorUnits: r.TotalMinorUnits}
	}
	return out, more, nil
}
