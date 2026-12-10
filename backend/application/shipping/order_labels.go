package shipping

import (
	"context"
	"fmt"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// OrderLabelsUseCase gives each order its current label: the newest
// shipment not cancelled. Orders without one are left out. Read only;
// powers the packing page's Packed tab.
type OrderLabelsUseCase struct {
	db        *gorm.DB
	shipments shippingDomain.ShipmentsByOrders
}

func NewOrderLabelsUseCase(db *gorm.DB, shipments shippingDomain.ShipmentsByOrders) *OrderLabelsUseCase {
	return &OrderLabelsUseCase{db: db, shipments: shipments}
}

func (uc *OrderLabelsUseCase) Execute(ctx context.Context, salesOrderIDs []string) (map[string]shippingDomain.Shipment, error) {
	out := map[string]shippingDomain.Shipment{}
	if len(salesOrderIDs) == 0 {
		return out, nil
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		all, err := uc.shipments.FindBySalesOrderIDs(ctx, salesOrderIDs)
		if err != nil {
			return err
		}
		for _, s := range all {
			if !s.IsActive() {
				continue
			}
			if current, ok := out[s.SalesOrderID]; !ok || s.CreatedAt.After(current.CreatedAt) {
				out[s.SalesOrderID] = s
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("orderLabels: %w", err)
	}
	return out, nil
}
