package shipping

import (
	"context"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// ShippingProvider is one way the shop can ship: a shipping connection
// or the built-in internal provider, whether it is turned on, and the
// built-in carriers it can ship with.
type ShippingProvider struct {
	ID       string
	Kind     integrationsDomain.Provider
	StoreURL string
	Enabled  bool
	Carriers []shippingDomain.CarrierKey
}

// providerSource lists the shop's providers: every shipping connection,
// oldest first, then the internal provider.
type providerSource struct {
	connRepo integrationsDomain.ConnectionRepository
	support  shippingProviderSupport
}

func (s providerSource) list(ctx context.Context) ([]ShippingProvider, error) {
	all, err := s.connRepo.ListByTenant(ctx)
	if err != nil {
		return nil, err
	}
	var out []ShippingProvider
	for _, c := range shippingConnectionsOf(all, s.support) {
		out = append(out, ShippingProvider{ID: c.ID, Kind: c.Provider, StoreURL: string(c.StoreURL), Enabled: true, Carriers: carriersOf(c.Provider)})
	}
	internal := shippingDomain.ProviderInternal
	return append(out, ShippingProvider{ID: string(internal), Kind: internal, Enabled: true, Carriers: carriersOf(internal)}), nil
}

// kinds maps each provider id to its type, for ValidateMapping.
func (s providerSource) kinds(ctx context.Context) (map[string]integrationsDomain.Provider, error) {
	providers, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]integrationsDomain.Provider, len(providers))
	for _, p := range providers {
		out[p.ID] = p.Kind
	}
	return out, nil
}

func carriersOf(kind integrationsDomain.Provider) []shippingDomain.CarrierKey {
	var out []shippingDomain.CarrierKey
	for _, c := range shippingDomain.BuiltInCarriers() {
		if shippingDomain.ProviderShipsCarrier(kind, c.Key) {
			out = append(out, c.Key)
		}
	}
	return out
}

// ShippingProvidersUseCase lists the shop's providers and lets owners and
// admins turn one off (kept, but never suggested or offered in packing)
// or back on.
type ShippingProvidersUseCase struct {
	db        *gorm.DB
	providers providerSource
	prefs     shippingDomain.ShippingPreferencesRepository
	outbox    eventrecord.Enqueuer
	now       func() time.Time
}

func NewShippingProvidersUseCase(db *gorm.DB, connRepo integrationsDomain.ConnectionRepository, support shippingProviderSupport, prefs shippingDomain.ShippingPreferencesRepository, outbox eventrecord.Enqueuer, now func() time.Time) *ShippingProvidersUseCase {
	return &ShippingProvidersUseCase{db: db, providers: providerSource{connRepo: connRepo, support: support}, prefs: prefs, outbox: outbox, now: now}
}

func (uc *ShippingProvidersUseCase) List(ctx context.Context) ([]ShippingProvider, error) {
	var out []ShippingProvider
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		providers, err := uc.providers.list(ctx)
		if err != nil {
			return err
		}
		prefs, err := uc.prefs.Get(ctx)
		if err != nil {
			return err
		}
		for i := range providers {
			providers[i].Enabled = prefs == nil || !slices.Contains(prefs.DisabledProviders, providers[i].ID)
		}
		out = providers
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listShippingProviders: %w", err)
	}
	return out, nil
}

func (uc *ShippingProvidersUseCase) SetEnabled(ctx context.Context, id string, enabled bool) error {
	if !tenant.IsTenantAdmin(ctx) {
		return fmt.Errorf("setShippingProviderEnabled: %w", shippingDomain.ErrShippingConfigForbidden)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		kinds, err := uc.providers.kinds(ctx)
		if err != nil {
			return err
		}
		if _, ok := kinds[id]; !ok {
			return shippingDomain.ErrMappingProviderUnknown
		}
		before, err := uc.prefs.Get(ctx)
		if err != nil {
			return err
		}
		next := shippingDomain.ShippingPreferences{}
		if before != nil {
			next = *before
		}
		was := append([]string{}, next.DisabledProviders...)
		off := slices.DeleteFunc(append([]string{}, was...), func(p string) bool { return p == id })
		if !enabled {
			off = append(off, id)
		}
		if slices.Equal(off, was) {
			return nil
		}
		tenantID := tenant.IDFromContext(ctx)
		next.TenantID, next.DisabledProviders, next.UpdatedAt = tenantID, off, uc.now()
		if err := uc.prefs.Upsert(ctx, &next); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.ShippingPreferencesUpdated, tenantID,
			eventrecord.NewChanges().Set("disabled_providers", was, off))
	})
	if err != nil {
		return fmt.Errorf("setShippingProviderEnabled: %w", err)
	}
	return nil
}
