package shipping

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// MethodMappingsUseCase manages which carrier and providers each shop
// shipping method uses. Every role reads them (packing needs them);
// owners and admins change them.
type MethodMappingsUseCase struct {
	db        *gorm.DB
	mappings  shippingDomain.MethodMappingRepository
	carriers  shippingDomain.CustomCarrierRepository
	providers providerSource
	prefs     shippingDomain.ShippingPreferencesRepository
	outbox    eventrecord.Enqueuer
	now       func() time.Time
}

func NewMethodMappingsUseCase(db *gorm.DB, mappings shippingDomain.MethodMappingRepository, carriers shippingDomain.CustomCarrierRepository, connRepo integrationsDomain.ConnectionRepository, support shippingProviderSupport, prefs shippingDomain.ShippingPreferencesRepository, outbox eventrecord.Enqueuer, now func() time.Time) *MethodMappingsUseCase {
	return &MethodMappingsUseCase{db: db, mappings: mappings, carriers: carriers, providers: providerSource{connRepo: connRepo, support: support}, prefs: prefs, outbox: outbox, now: now}
}

// Suggest is what packing offers for an order with shippingMethod: the
// mapping's first provider that is on, and its carrier. Not mapped when
// the method has no mapping.
func (uc *MethodMappingsUseCase) Suggest(ctx context.Context, shippingMethod string) (shippingDomain.Suggestion, error) {
	var out shippingDomain.Suggestion
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		m, err := uc.mappings.FindByMethod(ctx, shippingMethod)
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
		out = shippingDomain.Suggest(m, disabled)
		return nil
	})
	if err != nil {
		return out, fmt.Errorf("suggestShipping: %w", err)
	}
	return out, nil
}

func (uc *MethodMappingsUseCase) List(ctx context.Context) ([]shippingDomain.MethodMapping, error) {
	var out []shippingDomain.MethodMapping
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.mappings.List(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listMethodMappings: %w", err)
	}
	return out, nil
}

func (uc *MethodMappingsUseCase) Create(ctx context.Context, in shippingDomain.MethodMappingInput) (*shippingDomain.MethodMapping, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("createMethodMapping: %w", shippingDomain.ErrShippingConfigForbidden)
	}
	var m *shippingDomain.MethodMapping
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		clean, err := uc.validate(ctx, in)
		if err != nil {
			return err
		}
		if existing, err := uc.mappings.FindByMethod(ctx, clean.ShippingMethod); err != nil {
			return err
		} else if existing != nil {
			return shippingDomain.ErrMappingMethodTaken
		}
		now := uc.now()
		m = &shippingDomain.MethodMapping{TenantID: tenant.IDFromContext(ctx), ShippingMethod: clean.ShippingMethod, Carrier: clean.Carrier,
			Providers: clean.Providers, CreatedAt: now, UpdatedAt: now}
		if err := uc.mappings.Create(ctx, m); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.MethodMappingCreated, m.ID,
			eventrecord.Data{"shipping_method": m.ShippingMethod, "carrier": string(m.Carrier), "providers": m.Providers})
	})
	if err != nil {
		return nil, fmt.Errorf("createMethodMapping: %w", err)
	}
	return m, nil
}

func (uc *MethodMappingsUseCase) Update(ctx context.Context, id string, in shippingDomain.MethodMappingInput) (*shippingDomain.MethodMapping, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("updateMethodMapping: %w", shippingDomain.ErrShippingConfigForbidden)
	}
	var m *shippingDomain.MethodMapping
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if m, err = uc.mappings.Get(ctx, id); err != nil {
			return err
		}
		clean, err := uc.validate(ctx, in)
		if err != nil {
			return err
		}
		if existing, err := uc.mappings.FindByMethod(ctx, clean.ShippingMethod); err != nil {
			return err
		} else if existing != nil && existing.ID != id {
			return shippingDomain.ErrMappingMethodTaken
		}
		before := *m
		m.ShippingMethod, m.Carrier, m.Providers, m.UpdatedAt = clean.ShippingMethod, clean.Carrier, clean.Providers, uc.now()
		if err := uc.mappings.Update(ctx, m); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.MethodMappingUpdated, m.ID, eventrecord.NewChanges().
			Set("shipping_method", before.ShippingMethod, m.ShippingMethod).
			Set("carrier", string(before.Carrier), string(m.Carrier)).
			Set("providers", before.Providers, m.Providers))
	})
	if err != nil {
		return nil, fmt.Errorf("updateMethodMapping: %w", err)
	}
	return m, nil
}

func (uc *MethodMappingsUseCase) Delete(ctx context.Context, id string) error {
	if !tenant.IsTenantAdmin(ctx) {
		return fmt.Errorf("deleteMethodMapping: %w", shippingDomain.ErrShippingConfigForbidden)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		m, err := uc.mappings.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := uc.mappings.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.MethodMappingDeleted, id, eventrecord.Data{"shipping_method": m.ShippingMethod})
	})
	if err != nil {
		return fmt.Errorf("deleteMethodMapping: %w", err)
	}
	return nil
}

func (uc *MethodMappingsUseCase) validate(ctx context.Context, in shippingDomain.MethodMappingInput) (shippingDomain.MethodMappingInput, error) {
	carriers, err := allCarriers(ctx, uc.carriers)
	if err != nil {
		return in, err
	}
	kinds, err := uc.providers.kinds(ctx)
	if err != nil {
		return in, err
	}
	return shippingDomain.ValidateMapping(in, carriers, kinds)
}
