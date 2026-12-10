package deliveries

import (
	"context"
	"fmt"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
)

type settingsGetter interface {
	Execute(ctx context.Context) (*deliveriesDomain.Settings, error)
}

type ownDeliveryMethodsSource interface {
	OwnDeliveryMethods(ctx context.Context) (omsDomain.OwnDeliveryMethods, error)
}

// MappedSettingsUseCase is the delivery settings with the own-delivery
// methods taken from the Shipping module's method mappings (a method whose
// mapping suggests the internal provider) instead of the old stored list.
type MappedSettingsUseCase struct {
	get     settingsGetter
	methods ownDeliveryMethodsSource
}

func NewMappedSettingsUseCase(get settingsGetter, methods ownDeliveryMethodsSource) *MappedSettingsUseCase {
	return &MappedSettingsUseCase{get: get, methods: methods}
}

func (uc *MappedSettingsUseCase) Execute(ctx context.Context) (*deliveriesDomain.Settings, error) {
	s, err := uc.get.Execute(ctx)
	if err != nil {
		return nil, err
	}
	methods, err := uc.methods.OwnDeliveryMethods(ctx)
	if err != nil {
		return nil, fmt.Errorf("getDeliverySettings: %w", err)
	}
	out := *s
	out.OwnDeliveryMethods = methods
	return &out, nil
}

// OwnDeliveryMethods is the mapped own-delivery methods.
func (uc *MappedSettingsUseCase) OwnDeliveryMethods(ctx context.Context) (omsDomain.OwnDeliveryMethods, error) {
	return uc.methods.OwnDeliveryMethods(ctx)
}
