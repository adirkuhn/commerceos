//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestDeliveryRoutingRepo_Integration covers: no key reads "", a key is set,
// replaced in place and deleted, and another tenant never sees it (read as
// the RLS-bound app role).
func TestDeliveryRoutingRepo_Integration(t *testing.T) {
	_, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	repo := repositories.NewDeliveryRoutingRepo(appDB)
	_, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	in := func(ctx context.Context, fn func(ctx context.Context) error) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, appDB, fn))
	}
	get := func(ctx context.Context) (key string) {
		in(ctx, func(ctx context.Context) error {
			var err error
			key, err = repo.Get(ctx)
			return err
		})
		return key
	}

	assert.Empty(t, get(ctx))
	in(ctx, func(ctx context.Context) error { return repo.Set(ctx, "enc-1", time.Now()) })
	in(ctx, func(ctx context.Context) error { return repo.Set(ctx, "enc-2", time.Now()) })
	assert.Equal(t, "enc-2", get(ctx))
	assert.Empty(t, get(otherCtx), "another tenant never sees it")
	in(ctx, func(ctx context.Context) error { return repo.Delete(ctx) })
	assert.Empty(t, get(ctx))
}

// TestDeliveryPlacesRepo_Integration covers: places are kept by key,
// updated in place, read in bulk, and per tenant.
func TestDeliveryPlacesRepo_Integration(t *testing.T) {
	_, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	repo := repositories.NewDeliveryPlacesRepo(appDB)
	_, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	in := func(ctx context.Context, fn func(ctx context.Context) error) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, appDB, fn))
	}
	get := func(ctx context.Context, keys ...string) (out map[string]deliveriesDomain.Point) {
		in(ctx, func(ctx context.Context) error {
			var err error
			out, err = repo.Get(ctx, keys)
			return err
		})
		return out
	}

	in(ctx, func(ctx context.Context) error {
		if err := repo.Put(ctx, "NL|1012LG|1", deliveriesDomain.Point{Lon: 4.1, Lat: 52.1}, time.Now()); err != nil {
			return err
		}
		if err := repo.Put(ctx, "NL|1012LG|1", deliveriesDomain.Point{Lon: 4.898, Lat: 52.377}, time.Now()); err != nil {
			return err
		}
		return repo.Put(ctx, "NL|3511BB|2", deliveriesDomain.Point{Lon: 5.1, Lat: 52.09}, time.Now())
	})

	got := get(ctx, "NL|1012LG|1", "NL|3511BB|2", "NL|9999ZZ|9")
	assert.Equal(t, map[string]deliveriesDomain.Point{
		"NL|1012LG|1": {Lon: 4.898, Lat: 52.377},
		"NL|3511BB|2": {Lon: 5.1, Lat: 52.09},
	}, got)
	assert.Empty(t, get(ctx), "no keys asked")
	assert.Empty(t, get(otherCtx, "NL|1012LG|1"), "another tenant never sees it")
}
