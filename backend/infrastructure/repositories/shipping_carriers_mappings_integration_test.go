//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	shippingDomain "github.com/adirkuhn/commerceos/domain/shipping"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func inTenant(t *testing.T, db *gorm.DB, ctx context.Context, fn func(ctx context.Context) error) {
	t.Helper()
	require.NoError(t, tenant.WithTenant(ctx, db, fn))
}

func TestCustomCarrierRepo_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	tenantID, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	repo := repositories.NewCustomCarrierRepo(app)
	now := time.Now().UTC().Truncate(time.Microsecond)

	snel := &shippingDomain.CustomCarrier{TenantID: tenantID, Name: "Snel Koeriers", CreatedAt: now, UpdatedAt: now}
	inTenant(t, app, ctx, func(ctx context.Context) error { return repo.Create(ctx, snel) })
	require.NotEmpty(t, snel.ID)

	// Names are unique per shop, without case.
	err := tenant.WithTenant(ctx, app, func(ctx context.Context) error {
		return repo.Create(ctx, &shippingDomain.CustomCarrier{TenantID: tenantID, Name: "snel koeriers", CreatedAt: now, UpdatedAt: now})
	})
	assert.ErrorIs(t, err, shippingDomain.ErrCarrierNameTaken)

	// Another shop may use the same name and never sees this one.
	otherID := tenant.IDFromContext(otherCtx)
	inTenant(t, app, otherCtx, func(ctx context.Context) error {
		return repo.Create(ctx, &shippingDomain.CustomCarrier{TenantID: otherID, Name: "Snel Koeriers", CreatedAt: now, UpdatedAt: now})
	})

	snel.Name = "Snel Koeriers BV"
	inTenant(t, app, ctx, func(ctx context.Context) error { return repo.Update(ctx, snel) })

	var list []shippingDomain.CustomCarrier
	inTenant(t, app, ctx, func(ctx context.Context) error {
		var err error
		list, err = repo.List(ctx)
		return err
	})
	require.Len(t, list, 1)
	assert.Equal(t, "Snel Koeriers BV", list[0].Name)

	inTenant(t, app, ctx, func(ctx context.Context) error { return repo.Delete(ctx, snel.ID) })
	err = tenant.WithTenant(ctx, app, func(ctx context.Context) error {
		_, err := repo.Get(ctx, snel.ID)
		return err
	})
	assert.ErrorIs(t, err, shippingDomain.ErrCarrierNotFound)
}

func TestMethodMappingRepo_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	app := newAppRoleDB(t, dsn)
	tenantID, ctx := newTestTenant()
	otherID, otherCtx := newTestTenant()
	repo := repositories.NewMethodMappingRepo(app)
	now := time.Now().UTC().Truncate(time.Microsecond)

	frozen := &shippingDomain.MethodMapping{TenantID: tenantID, ShippingMethod: "cb_frozen_delivery", Carrier: shippingDomain.CarrierKeyOwn,
		Providers: []string{"internal"}, CreatedAt: now, UpdatedAt: now}
	flat := &shippingDomain.MethodMapping{TenantID: tenantID, ShippingMethod: "flat_rate", Carrier: shippingDomain.CarrierKeyPostNL,
		Providers: []string{"conn-b", "conn-a"}, CreatedAt: now, UpdatedAt: now}
	inTenant(t, app, ctx, func(ctx context.Context) error {
		if err := repo.Create(ctx, frozen); err != nil {
			return err
		}
		return repo.Create(ctx, flat)
	})
	inTenant(t, app, otherCtx, func(ctx context.Context) error {
		return repo.Create(ctx, &shippingDomain.MethodMapping{TenantID: otherID, ShippingMethod: "flat_rate", Carrier: shippingDomain.CarrierKeyDPD,
			Providers: []string{"conn-x"}, CreatedAt: now, UpdatedAt: now})
	})

	// One mapping per method.
	err := tenant.WithTenant(ctx, app, func(ctx context.Context) error {
		return repo.Create(ctx, &shippingDomain.MethodMapping{TenantID: tenantID, ShippingMethod: "flat_rate", Carrier: shippingDomain.CarrierKeyDPD,
			Providers: []string{"conn-a"}, CreatedAt: now, UpdatedAt: now})
	})
	assert.ErrorIs(t, err, shippingDomain.ErrMappingMethodTaken)

	var (
		list    []shippingDomain.MethodMapping
		found   *shippingDomain.MethodMapping
		missing *shippingDomain.MethodMapping
		count   int64
	)
	inTenant(t, app, ctx, func(ctx context.Context) error {
		var err error
		if list, err = repo.List(ctx); err != nil {
			return err
		}
		if found, err = repo.FindByMethod(ctx, "flat_rate"); err != nil {
			return err
		}
		if missing, err = repo.FindByMethod(ctx, "pickup"); err != nil {
			return err
		}
		count, err = repo.CountByCarrier(ctx, shippingDomain.CarrierKeyPostNL)
		return err
	})
	require.Len(t, list, 2, "the other shop's mapping is not listed")
	require.NotNil(t, found)
	assert.Equal(t, []string{"conn-b", "conn-a"}, found.Providers, "provider order is kept")
	assert.Equal(t, shippingDomain.CarrierKeyPostNL, found.Carrier)
	assert.Nil(t, missing)
	assert.Equal(t, int64(1), count)

	flat.Carrier, flat.Providers = shippingDomain.CarrierKeyDPD, []string{"conn-a"}
	inTenant(t, app, ctx, func(ctx context.Context) error { return repo.Update(ctx, flat) })
	inTenant(t, app, ctx, func(ctx context.Context) error {
		var err error
		found, err = repo.Get(ctx, flat.ID)
		return err
	})
	assert.Equal(t, shippingDomain.CarrierKeyDPD, found.Carrier)
	assert.Equal(t, []string{"conn-a"}, found.Providers)

	inTenant(t, app, ctx, func(ctx context.Context) error { return repo.Delete(ctx, flat.ID) })
	err = tenant.WithTenant(ctx, app, func(ctx context.Context) error { return repo.Delete(ctx, flat.ID) })
	assert.ErrorIs(t, err, shippingDomain.ErrMappingNotFound)
}

func TestShippingPreferencesRepo_Integration_DisabledProviders(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewShippingPreferencesRepo(db)

	inTenant(t, db, ctx, func(ctx context.Context) error {
		return repo.Upsert(ctx, &shippingDomain.ShippingPreferences{TenantID: tenant.IDFromContext(ctx), UpdatedAt: time.Now()})
	})
	var got *shippingDomain.ShippingPreferences
	inTenant(t, db, ctx, func(ctx context.Context) error {
		var err error
		got, err = repo.Get(ctx)
		return err
	})
	assert.Equal(t, []string{}, got.DisabledProviders, "none turned off")

	got.DisabledProviders = []string{"internal"}
	inTenant(t, db, ctx, func(ctx context.Context) error { return repo.Upsert(ctx, got) })
	inTenant(t, db, ctx, func(ctx context.Context) error {
		var err error
		got, err = repo.Get(ctx)
		return err
	})
	assert.Equal(t, []string{"internal"}, got.DisabledProviders)
}
