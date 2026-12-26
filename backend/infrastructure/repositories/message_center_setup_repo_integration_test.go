//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestMessageCenterSetupRepo_Integration_claimsATenantOnce(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewMessageCenterSetupRepo(db)
	claim := func(ctx context.Context) bool {
		var ok bool
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			ok, err = repo.Claim(ctx, time.Now())
			return err
		}))
		return ok
	}

	require.True(t, claim(ctx))
	require.False(t, claim(ctx), "second claim seeds nothing")

	_, otherCtx := newTestTenant()
	require.True(t, claim(otherCtx), "claims are per tenant")
}

func TestMessageCenterSetupRepo_Integration_listsUnseededTenants(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewMessageCenterSetupRepo(db)
	settings := repositories.NewTenantSettingsRepo(db)
	newTenant := func() (string, context.Context) {
		id, ctx := newTestTenant()
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			return settings.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: id, UpdatedAt: time.Now()})
		}))
		return id, ctx
	}
	freshID, _ := newTenant()
	doneID, doneCtx := newTenant()
	require.NoError(t, tenant.WithTenant(doneCtx, db, func(ctx context.Context) error {
		_, err := repo.Claim(ctx, time.Now())
		return err
	}))

	var ids []string
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		var err error
		ids, err = repo.ListUnseededTenants(ctx)
		return err
	}))

	require.Contains(t, ids, freshID)
	require.NotContains(t, ids, doneID)
}

func TestMessageCenterSetupRepo_Integration_recordsEachDefaultOnceAndListsShopsMissingOne(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewMessageCenterSetupRepo(db)
	settings := repositories.NewTenantSettingsRepo(db)
	inTenant := func(ctx context.Context, fn func(ctx context.Context) error) {
		require.NoError(t, tenant.WithTenant(ctx, db, fn))
	}
	id, ctx := newTestTenant()
	inTenant(ctx, func(ctx context.Context) error {
		return settings.Upsert(ctx, &settingsDomain.TenantSettings{TenantID: id, UpdatedAt: time.Now()})
	})
	claim := func(key string) bool {
		var ok bool
		inTenant(ctx, func(ctx context.Context) error {
			var err error
			ok, err = repo.ClaimDefault(ctx, key, time.Now())
			return err
		})
		return ok
	}
	missing := func(keys ...string) []string {
		var ids []string
		inTenant(tenant.WithSuperAdmin(context.Background()), func(ctx context.Context) error {
			var err error
			ids, err = repo.ListTenantsMissingDefaults(ctx, keys)
			return err
		})
		return ids
	}

	require.Contains(t, missing("a", "b"), id)
	require.True(t, claim("a"))
	require.False(t, claim("a"), "given once")
	require.Contains(t, missing("a", "b"), id, "b is still missing")
	require.True(t, claim("b"))
	require.NotContains(t, missing("a", "b"), id)

	var keys []string
	inTenant(ctx, func(ctx context.Context) error {
		var err error
		keys, err = repo.SeededDefaults(ctx)
		return err
	})
	require.Equal(t, []string{"a", "b"}, keys)

	_, otherCtx := newTestTenant()
	inTenant(otherCtx, func(ctx context.Context) error {
		keys, _ = repo.SeededDefaults(ctx)
		return nil
	})
	require.Empty(t, keys, "per tenant")
}
