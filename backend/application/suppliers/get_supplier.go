package suppliers

import (
	"context"
	"fmt"

	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// GetSupplierUseCase reads one supplier of the current tenant.
type GetSupplierUseCase struct {
	db           *gorm.DB
	supplierRepo suppliersDomain.SupplierRepository
}

func NewGetSupplierUseCase(db *gorm.DB, supplierRepo suppliersDomain.SupplierRepository) *GetSupplierUseCase {
	return &GetSupplierUseCase{db: db, supplierRepo: supplierRepo}
}

func (uc *GetSupplierUseCase) Execute(ctx context.Context, id string) (*suppliersDomain.Supplier, error) {
	var supplier *suppliersDomain.Supplier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		supplier, err = uc.supplierRepo.FindByID(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getSupplier: %w", err)
	}
	return supplier, nil
}
