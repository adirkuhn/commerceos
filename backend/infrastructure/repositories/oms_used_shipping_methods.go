package repositories

import (
	"context"
	"fmt"
	"time"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// UsedShippingMethods implements omsDomain.UsedShippingMethodsReader: one
// row per shipping method on the tenant's orders, with the title of its
// latest order, most used first.
func (r *SalesOrderRepo) UsedShippingMethods(ctx context.Context) ([]omsDomain.UsedShippingMethod, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Method     string
		Title      string
		Orders     int
		LastUsedAt time.Time
	}
	err = tx.Raw(`
		SELECT shipping_method AS method,
		       (ARRAY_AGG(shipping_method_title ORDER BY occurred_at DESC))[1] AS title,
		       COUNT(*) AS orders,
		       MAX(occurred_at) AS last_used_at
		  FROM sales_orders
		 WHERE shipping_method <> ''
		 GROUP BY shipping_method
		 ORDER BY orders DESC, method`).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("usedShippingMethods: %w", err)
	}
	out := make([]omsDomain.UsedShippingMethod, len(rows))
	for i, row := range rows {
		out[i] = omsDomain.UsedShippingMethod{Method: row.Method, Title: row.Title, Orders: row.Orders, LastUsedAt: row.LastUsedAt.UTC()}
	}
	return out, nil
}

var _ omsDomain.UsedShippingMethodsReader = (*SalesOrderRepo)(nil)
