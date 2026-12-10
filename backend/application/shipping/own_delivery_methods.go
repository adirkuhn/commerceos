package shipping

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// MappedOwnDeliveryMethods is which shop shipping methods are own
// deliveries, read from the method mappings: a method whose mapping
// suggests the internal provider. It replaces the old own-delivery list
// in the delivery settings.
type MappedOwnDeliveryMethods struct {
	db       *gorm.DB
	mappings shippingDomain.MethodMappingRepository
	prefs    shippingDomain.ShippingPreferencesRepository
}

func NewMappedOwnDeliveryMethods(db *gorm.DB, mappings shippingDomain.MethodMappingRepository, prefs shippingDomain.ShippingPreferencesRepository) *MappedOwnDeliveryMethods {
	return &MappedOwnDeliveryMethods{db: db, mappings: mappings, prefs: prefs}
}

func (uc *MappedOwnDeliveryMethods) OwnDeliveryMethods(ctx context.Context) (omsDomain.OwnDeliveryMethods, error) {
	var out omsDomain.OwnDeliveryMethods
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		mappings, err := uc.mappings.List(ctx)
		if err != nil {
			return err
		}
		prefs, err := uc.prefs.Get(ctx)
		if err != nil {
			return err
		}
		var disabled []string
		if prefs != nil {
			disabled = prefs.DisabledProviders
		}
		out = omsDomain.NewOwnDeliveryMethods(shippingDomain.OwnDeliveryMethods(mappings, disabled))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("ownDeliveryMethods: %w", err)
	}
	return out, nil
}
