package deliveries

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// CouriersUseCase manages the shop's couriers. Every role reads them (to
// assign orders); owners and admins add, change and delete them.
type CouriersUseCase struct {
	db          *gorm.DB
	couriers    deliveriesDomain.CourierRepository
	assignments deliveriesDomain.AssignmentRepository
	outbox      eventrecord.Enqueuer
	now         func() time.Time
}

func NewCouriersUseCase(db *gorm.DB, couriers deliveriesDomain.CourierRepository, assignments deliveriesDomain.AssignmentRepository, outbox eventrecord.Enqueuer, now func() time.Time) *CouriersUseCase {
	return &CouriersUseCase{db: db, couriers: couriers, assignments: assignments, outbox: outbox, now: now}
}

func (uc *CouriersUseCase) List(ctx context.Context) ([]deliveriesDomain.Courier, error) {
	var out []deliveriesDomain.Courier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.couriers.List(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listCouriers: %w", err)
	}
	return out, nil
}

func (uc *CouriersUseCase) Get(ctx context.Context, id string) (*deliveriesDomain.Courier, error) {
	var out *deliveriesDomain.Courier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.couriers.Get(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getCourier: %w", err)
	}
	return out, nil
}

func (uc *CouriersUseCase) Create(ctx context.Context, in deliveriesDomain.CourierInput) (*deliveriesDomain.Courier, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("createCourier: %w", deliveriesDomain.ErrCourierForbidden)
	}
	var c *deliveriesDomain.Courier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		c, err = deliveriesDomain.NewCourier(tenant.IDFromContext(ctx), in)
		if err != nil {
			return err
		}
		c.CreatedAt, c.UpdatedAt = uc.now(), uc.now()
		if err := uc.couriers.Create(ctx, c); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.CourierCreated, c.ID)
	})
	if err != nil {
		return nil, fmt.Errorf("createCourier: %w", err)
	}
	return c, nil
}

func (uc *CouriersUseCase) Update(ctx context.Context, id string, in deliveriesDomain.CourierInput) (*deliveriesDomain.Courier, error) {
	if !tenant.IsTenantAdmin(ctx) {
		return nil, fmt.Errorf("updateCourier: %w", deliveriesDomain.ErrCourierForbidden)
	}
	var c *deliveriesDomain.Courier
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		c, err = uc.couriers.Get(ctx, id)
		if err != nil {
			return err
		}
		before := *c
		if err := c.Apply(in); err != nil {
			return err
		}
		c.UpdatedAt = uc.now()
		if err := uc.couriers.Update(ctx, c); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.CourierUpdated, c.ID, courierChanges(before, *c))
	})
	if err != nil {
		return nil, fmt.Errorf("updateCourier: %w", err)
	}
	return c, nil
}

// Delete removes a courier that never had a delivery; one with deliveries
// is archived instead (Active false), keeping its history.
func (uc *CouriersUseCase) Delete(ctx context.Context, id string) error {
	if !tenant.IsTenantAdmin(ctx) {
		return fmt.Errorf("deleteCourier: %w", deliveriesDomain.ErrCourierForbidden)
	}
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		n, err := uc.assignments.CountForCourier(ctx, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return deliveriesDomain.ErrCourierInUse
		}
		if err := uc.couriers.Delete(ctx, id); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.CourierDeleted, id)
	})
	if err != nil {
		return fmt.Errorf("deleteCourier: %w", err)
	}
	return nil
}

func courierChanges(before, after deliveriesDomain.Courier) eventrecord.Changes {
	return eventrecord.NewChanges().
		Set("name", before.Name, after.Name).
		Set("kind", string(before.Kind), string(after.Kind)).
		Set("email", before.Email, after.Email).
		Set("phone", before.Phone, after.Phone).
		Set("currency_code", before.CurrencyCode, after.CurrencyCode).
		Set("vat_rate_basis_points", before.VATRateBasisPoints, after.VATRateBasisPoints).
		Set("default_rate", rateFields(before.DefaultRate), rateFields(after.DefaultRate)).
		Set("method_rates", methodRateFields(before.MethodRates), methodRateFields(after.MethodRates)).
		Set("active", before.Active, after.Active)
}

func rateFields(r deliveriesDomain.Rate) map[string]int64 {
	return map[string]int64{"fixed_minor": r.FixedMinor, "per_km_minor": r.PerKmMinor}
}

func methodRateFields(rates map[string]deliveriesDomain.Rate) map[string]map[string]int64 {
	out := make(map[string]map[string]int64, len(rates))
	for method, r := range rates {
		out[method] = rateFields(r)
	}
	return out
}
