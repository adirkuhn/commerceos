package shipping

import (
	"context"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

// FulfillmentOrderShipper marks an order Shipped through
// MarkOrderShippedOnFulfillment, the same path a carrier's first scan
// takes: the sales-order update use case pushes the status to the channel
// (Woo "on-hold"), notifies the customer and so on. Orders not Pending or
// Processing are left alone.
type FulfillmentOrderShipper struct {
	db      *gorm.DB
	orders  omsDomain.SalesOrderRepository
	updater SalesOrderStatusUpdater
}

func NewFulfillmentOrderShipper(db *gorm.DB, orders omsDomain.SalesOrderRepository, updater SalesOrderStatusUpdater) *FulfillmentOrderShipper {
	return &FulfillmentOrderShipper{db: db, orders: orders, updater: updater}
}

func (s *FulfillmentOrderShipper) MarkShipped(ctx context.Context, salesOrderID string) error {
	return MarkOrderShippedOnFulfillment(ctx, s.db, s.orders, s.updater, salesOrderID, false)
}
