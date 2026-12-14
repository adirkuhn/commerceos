package repositories

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
)

// OrderCustomerReader reads each order's customer for the deliveries
// module (a read model over sales_orders, inside the caller's tenant tx).
type OrderCustomerReader struct{}

var _ deliveriesDomain.OrderCustomerReader = OrderCustomerReader{}

func NewOrderCustomerReader(*gorm.DB) OrderCustomerReader { return OrderCustomerReader{} }

func (OrderCustomerReader) CustomerIDs(ctx context.Context, salesOrderIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(salesOrderIDs) == 0 {
		return out, nil
	}
	tx, err := deliveriesTx(ctx, "orderCustomerReader")
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         string
		CustomerID string
	}
	if err := tx.Table("sales_orders").Select("id, customer_id").
		Where("id IN ? AND customer_id IS NOT NULL", salesOrderIDs).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("orderCustomerReader.CustomerIDs: %w", err)
	}
	for _, r := range rows {
		out[r.ID] = r.CustomerID
	}
	return out, nil
}
