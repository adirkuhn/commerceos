package shipping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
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

// moduleChecker answers whether a module is on for the shop
// (application/settings.ModuleGate).
type moduleChecker interface {
	Enabled(ctx context.Context, id settingsDomain.Module) (bool, error)
}

// OwnDeliveryCheck refuses carrier work (a label, a MyParcel order) for an
// order the shop delivers itself: a booked delivery, or an own-delivery
// shipping method. Only while the Deliveries module is on: a shop that
// turned it off ships every order by carrier.
type OwnDeliveryCheck struct {
	db          *gorm.DB
	orders      salesOrderTotalGetter
	ownDelivery ownDeliveryMethodsSource
	modules     moduleChecker
}

func NewOwnDeliveryCheck(db *gorm.DB, orders salesOrderTotalGetter, ownDelivery ownDeliveryMethodsSource, modules moduleChecker) *OwnDeliveryCheck {
	return &OwnDeliveryCheck{db: db, orders: orders, ownDelivery: ownDelivery, modules: modules}
}

// Allow returns nil when a carrier may handle the order.
func (c *OwnDeliveryCheck) Allow(ctx context.Context, salesOrderID string) error {
	on, err := c.modules.Enabled(ctx, settingsDomain.ModuleDeliveries)
	if err != nil {
		return fmt.Errorf("deliveries module: %w", err)
	}
	if !on {
		return nil
	}
	methods, err := c.ownDelivery.OwnDeliveryMethods(ctx)
	if err != nil {
		return fmt.Errorf("own delivery methods: %w", err)
	}
	var order *omsDomain.SalesOrder
	err = tenant.WithTenant(ctx, c.db, func(ctx context.Context) error {
		order, err = c.orders.FindByID(ctx, salesOrderID)
		return err
	})
	if err != nil {
		return err
	}
	return order.CanCreateCarrierLabel(methods)
}

// OwnDeliveryLabelGuard wraps label creation with OwnDeliveryCheck, so no
// carrier is called and no label bought for an own delivery.
type OwnDeliveryLabelGuard struct {
	inner carrierLabelCreator
	check *OwnDeliveryCheck
}

func NewOwnDeliveryLabelGuard(inner carrierLabelCreator, check *OwnDeliveryCheck) *OwnDeliveryLabelGuard {
	return &OwnDeliveryLabelGuard{inner: inner, check: check}
}

func (g *OwnDeliveryLabelGuard) Execute(ctx context.Context, in CreateShipmentInput) (*shippingDomain.Shipment, error) {
	if err := g.check.Allow(ctx, in.SalesOrderID); err != nil {
		return nil, fmt.Errorf("createShipment: %w", err)
	}
	return g.inner.Execute(ctx, in)
}

// OwnDeliveryExportGuard wraps the MyParcel order export with
// OwnDeliveryCheck: an own delivery is never handed to MyParcel.
type OwnDeliveryExportGuard struct {
	inner myParcelOrderExporter
	check *OwnDeliveryCheck
}

func NewOwnDeliveryExportGuard(inner myParcelOrderExporter, check *OwnDeliveryCheck) *OwnDeliveryExportGuard {
	return &OwnDeliveryExportGuard{inner: inner, check: check}
}

func (g *OwnDeliveryExportGuard) Execute(ctx context.Context, in ExportMyParcelOrderInput) (*shippingDomain.MyParcelFulfilmentOrder, error) {
	if err := g.check.Allow(ctx, in.SalesOrderID); err != nil {
		return nil, fmt.Errorf("exportMyParcelOrder: %w", err)
	}
	return g.inner.Execute(ctx, in)
}
