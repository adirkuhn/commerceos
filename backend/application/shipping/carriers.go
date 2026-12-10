package shipping

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// CarriersUseCase lists the carriers a mapping can use (built-in first,
// then the shop's own) and lets owners and admins add, rename and delete
// the shop's own ones.
type CarriersUseCase struct {
	db       *gorm.DB
	carriers shippingDomain.CustomCarrierRepository
	mappings shippingDomain.MethodMappingRepository
	outbox   eventrecord.Enqueuer
	now      func() time.Time
}

func NewCarriersUseCase(db *gorm.DB, carriers shippingDomain.CustomCarrierRepository, mappings shippingDomain.MethodMappingRepository, outbox eventrecord.Enqueuer, now func() time.Time) *CarriersUseCase {
	return &CarriersUseCase{db: db, carriers: carriers, mappings: mappings, outbox: outbox, now: now}
}

func (uc *CarriersUseCase) List(ctx context.Context) ([]shippingDomain.CarrierInfo, error) {
	var out []shippingDomain.CarrierInfo
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = allCarriers(ctx, uc.carriers)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listCarriers: %w", err)
	}
	return out, nil
}

// allCarriers is the built-in carriers followed by the shop's own.
func allCarriers(ctx context.Context, repo shippingDomain.CustomCarrierRepository) ([]shippingDomain.CarrierInfo, error) {
	custom, err := repo.List(ctx)
	if err != nil {
		return nil, err
	}
	out := shippingDomain.BuiltInCarriers()
	for _, c := range custom {
		out = append(out, c.Info())
	}
	return out, nil
}

func (uc *CarriersUseCase) Create(ctx context.Context, name string) (*shippingDomain.CustomCarrier, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("createCarrier: %w", shippingDomain.ErrShippingConfigForbidden)
	}
	var c *shippingDomain.CustomCarrier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		taken, err := uc.customInfos(ctx, "")
		if err != nil {
			return err
		}
		clean, err := shippingDomain.NormalizeCarrierName(name, taken)
		if err != nil {
			return err
		}
		now := uc.now()
		c = &shippingDomain.CustomCarrier{TenantID: tenant.IDFromContext(ctx), Name: clean, CreatedAt: now, UpdatedAt: now}
		if err := uc.carriers.Create(ctx, c); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.CarrierCreated, c.ID, eventrecord.Data{"name": c.Name})
	})
	if err != nil {
		return nil, fmt.Errorf("createCarrier: %w", err)
	}
	return c, nil
}

func (uc *CarriersUseCase) Rename(ctx context.Context, id, name string) (*shippingDomain.CustomCarrier, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("renameCarrier: %w", shippingDomain.ErrShippingConfigForbidden)
	}
	var c *shippingDomain.CustomCarrier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		if c, err = uc.carriers.Get(ctx, id); err != nil {
			return err
		}
		taken, err := uc.customInfos(ctx, id)
		if err != nil {
			return err
		}
		clean, err := shippingDomain.NormalizeCarrierName(name, taken)
		if err != nil {
			return err
		}
		before := c.Name
		c.Name, c.UpdatedAt = clean, uc.now()
		if err := uc.carriers.Update(ctx, c); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.CarrierUpdated, c.ID, eventrecord.NewChanges().Set("name", before, c.Name))
	})
	if err != nil {
		return nil, fmt.Errorf("renameCarrier: %w", err)
	}
	return c, nil
}

// Delete removes one of the shop's own carriers; one a mapping still uses
// is refused, so no mapping points at nothing.
func (uc *CarriersUseCase) Delete(ctx context.Context, id string) error {
	if !tenant.IsTenantAdmin(ctx) {
		return fmt.Errorf("deleteCarrier: %w", shippingDomain.ErrShippingConfigForbidden)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		n, err := uc.mappings.CountByCarrier(ctx, shippingDomain.CarrierKey(id))
		if err != nil {
			return err
		}
		if n > 0 {
			return shippingDomain.ErrCarrierInUse
		}
		if err := uc.carriers.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.CarrierDeleted, id)
	})
	if err != nil {
		return fmt.Errorf("deleteCarrier: %w", err)
	}
	return nil
}

// customInfos is the shop's own carriers except the one with id skip (the
// one being renamed may keep its name).
func (uc *CarriersUseCase) customInfos(ctx context.Context, skip string) ([]shippingDomain.CarrierInfo, error) {
	custom, err := uc.carriers.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]shippingDomain.CarrierInfo, 0, len(custom))
	for _, c := range custom {
		if c.ID != skip {
			out = append(out, c.Info())
		}
	}
	return out, nil
}
