package oms

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ListUsedShippingMethodsUseCase lists the shipping methods the shop's
// orders came in with, so other modules (couriers' rates, own delivery)
// offer them by name. Read only.
type ListUsedShippingMethodsUseCase struct {
	db     *gorm.DB
	reader omsDomain.UsedShippingMethodsReader
}

func NewListUsedShippingMethodsUseCase(db *gorm.DB, reader omsDomain.UsedShippingMethodsReader) *ListUsedShippingMethodsUseCase {
	return &ListUsedShippingMethodsUseCase{db: db, reader: reader}
}

func (uc *ListUsedShippingMethodsUseCase) Execute(ctx context.Context) ([]omsDomain.UsedShippingMethod, error) {
	var out []omsDomain.UsedShippingMethod
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.reader.UsedShippingMethods(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listUsedShippingMethods: %w", err)
	}
	return out, nil
}
