package inventory

import (
	"context"
	"fmt"

	invDomain "github.com/adirkuhn/commerceos/domain/inventory"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// warehouseFinder is the one repository method GetWarehouseUseCase needs.
type warehouseFinder interface {
	FindByID(ctx context.Context, id string) (*invDomain.Warehouse, error)
}

// GetWarehouseUseCase reads one warehouse, for its hover card.
// Read-only: no event.
type GetWarehouseUseCase struct {
	db         *gorm.DB
	warehouses warehouseFinder
}

func NewGetWarehouseUseCase(db *gorm.DB, warehouses warehouseFinder) *GetWarehouseUseCase {
	return &GetWarehouseUseCase{db: db, warehouses: warehouses}
}

// Execute returns invDomain.ErrWarehouseNotFound for an unknown warehouse.
func (uc *GetWarehouseUseCase) Execute(ctx context.Context, id string) (*invDomain.Warehouse, error) {
	var out *invDomain.Warehouse
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.warehouses.FindByID(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getWarehouse: %w", err)
	}
	return out, nil
}
