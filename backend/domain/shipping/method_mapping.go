package shipping

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
)

// MethodMapping says how orders with one shop shipping method are
// shipped: with which carrier, through which providers in order of
// preference. A provider is a shipping connection's id or
// ProviderInternal. Packing suggests the first enabled provider.
type MethodMapping struct {
	ID             string
	TenantID       string
	ShippingMethod string
	Carrier        CarrierKey
	Providers      []string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// MethodMappingInput is a mapping as the merchant types it.
type MethodMappingInput struct {
	ShippingMethod string
	Carrier        CarrierKey
	Providers      []string
}

var (
	ErrMappingNotFound          = errs.New("MAPPING_NOT_FOUND", "shipping method mapping not found")
	ErrMappingMethodRequired    = errs.New("MAPPING_METHOD_REQUIRED", "a mapping needs a shipping method")
	ErrMappingMethodTaken       = errs.New("MAPPING_METHOD_TAKEN", "this shipping method already has a mapping")
	ErrMappingCarrierUnknown    = errs.New("MAPPING_CARRIER_UNKNOWN", "pick one of the shop's carriers")
	ErrMappingProvidersRequired = errs.New("MAPPING_PROVIDERS_REQUIRED", "a mapping needs at least one provider")
	ErrMappingProviderUnknown   = errs.New("MAPPING_PROVIDER_UNKNOWN", "pick one of the shop's shipping providers")
	ErrMappingProviderRepeated  = errs.New("MAPPING_PROVIDER_REPEATED", "a provider can be in the list only once")
	ErrMappingProviderCantShip  = errs.New("MAPPING_PROVIDER_CANT_SHIP", "this provider cannot ship with the chosen carrier")
)

// ValidateMapping trims in and checks it against the shop's carriers and
// providers (provider id -> provider type, ProviderInternal included).
func ValidateMapping(in MethodMappingInput, carriers []CarrierInfo, providers map[string]integrationsDomain.Provider) (MethodMappingInput, error) {
	in.ShippingMethod = strings.TrimSpace(in.ShippingMethod)
	if in.ShippingMethod == "" {
		return in, ErrMappingMethodRequired
	}
	if !hasCarrier(carriers, in.Carrier) {
		return in, ErrMappingCarrierUnknown
	}
	if len(in.Providers) == 0 {
		return in, ErrMappingProvidersRequired
	}
	seen := map[string]bool{}
	for _, p := range in.Providers {
		kind, ok := providers[p]
		if !ok {
			return in, ErrMappingProviderUnknown
		}
		if seen[p] {
			return in, ErrMappingProviderRepeated
		}
		seen[p] = true
		if !ProviderShipsCarrier(kind, in.Carrier) {
			return in, ErrMappingProviderCantShip
		}
	}
	return in, nil
}

func hasCarrier(carriers []CarrierInfo, key CarrierKey) bool {
	for _, c := range carriers {
		if c.Key == key {
			return true
		}
	}
	return false
}

// SuggestedProvider is the first of the mapping's providers that is not
// turned off; "" when every one is.
func (m MethodMapping) SuggestedProvider(disabled []string) string {
	off := map[string]bool{}
	for _, d := range disabled {
		off[d] = true
	}
	for _, p := range m.Providers {
		if !off[p] {
			return p
		}
	}
	return ""
}

// MethodMappingRepository persists the shop's shipping-method mappings.
type MethodMappingRepository interface {
	List(ctx context.Context) ([]MethodMapping, error)
	Get(ctx context.Context, id string) (*MethodMapping, error)
	// FindByMethod returns nil, nil when the method has no mapping.
	FindByMethod(ctx context.Context, shippingMethod string) (*MethodMapping, error)
	Create(ctx context.Context, m *MethodMapping) error
	Update(ctx context.Context, m *MethodMapping) error
	Delete(ctx context.Context, id string) error
	CountByCarrier(ctx context.Context, carrier CarrierKey) (int64, error)
}

// OwnDeliveryMethods is the shop shipping methods it delivers itself: those
// whose mapping suggests the internal provider (the first provider not
// turned off). Sorted, as the mappings come.
func OwnDeliveryMethods(mappings []MethodMapping, disabled []string) []string {
	out := []string{}
	for _, m := range mappings {
		if m.SuggestedProvider(disabled) == string(ProviderInternal) {
			out = append(out, m.ShippingMethod)
		}
	}
	return out
}

// Suggestion is what packing offers for an order's shipping method.
type Suggestion struct {
	// Mapped is false when the method has no mapping: packing asks the
	// user to map it and falls back to the default connection.
	Mapped bool
	// ProviderID is the first provider of the mapping not turned off; ""
	// when every one is off.
	ProviderID string
	Carrier    CarrierKey
	// CarrierID is the carrier id a label is created with; nil for own
	// delivery and custom carriers.
	CarrierID *Carrier
}

// Suggest is the suggestion for a method's mapping (nil: not mapped).
func Suggest(m *MethodMapping, disabled []string) Suggestion {
	if m == nil {
		return Suggestion{}
	}
	s := Suggestion{Mapped: true, ProviderID: m.SuggestedProvider(disabled), Carrier: m.Carrier}
	if id, ok := CarrierIDFor(m.Carrier); ok {
		s.CarrierID = &id
	}
	return s
}
