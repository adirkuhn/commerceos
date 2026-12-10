package shipping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// carrierLabelCreator is CreateShipmentUseCase, narrowed to point of use.
type carrierLabelCreator interface {
	Execute(ctx context.Context, in CreateShipmentInput) (*shippingDomain.Shipment, error)
}

// ownDeliveryMethodsSource is the shop's own-delivery shipping methods
// (application/deliveries).
type ownDeliveryMethodsSource interface {
	OwnDeliveryMethods(ctx context.Context) (omsDomain.OwnDeliveryMethods, error)
}

// OwnDeliveryLabelGuard wraps label creation: an order the shop delivers
// itself (a booked delivery, or an own-delivery shipping method) is refused
// before any carrier is called, so no label is ever bought for it.
type OwnDeliveryLabelGuard struct {
	inner       carrierLabelCreator
	db          *gorm.DB
	orders      salesOrderTotalGetter
	ownDelivery ownDeliveryMethodsSource
}

func NewOwnDeliveryLabelGuard(inner carrierLabelCreator, db *gorm.DB, orders salesOrderTotalGetter, ownDelivery ownDeliveryMethodsSource) *OwnDeliveryLabelGuard {
	return &OwnDeliveryLabelGuard{inner: inner, db: db, orders: orders, ownDelivery: ownDelivery}
}

func (g *OwnDeliveryLabelGuard) Execute(ctx context.Context, in CreateShipmentInput) (*shippingDomain.Shipment, error) {
	methods, err := g.ownDelivery.OwnDeliveryMethods(ctx)
	if err != nil {
		return nil, fmt.Errorf("createShipment: own delivery methods: %w", err)
	}
	var order *omsDomain.SalesOrder
	err = tenant.WithTenant(ctx, g.db, func(ctx context.Context) error {
		order, err = g.orders.FindByID(ctx, in.SalesOrderID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("createShipment: %w", err)
	}
	if err := order.CanCreateCarrierLabel(methods); err != nil {
		return nil, fmt.Errorf("createShipment: %w", err)
	}
	return g.inner.Execute(ctx, in)
}
