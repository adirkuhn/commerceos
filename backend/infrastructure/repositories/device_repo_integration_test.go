//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestDeviceRepo_Integration_LifecycleAndRLS(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewDeviceRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	userA, userB := uuid.NewString(), uuid.NewString()

	create := func(ctx context.Context, tenantID, userID, hash string) string {
		d := iamDomain.Device{TenantID: tenantID, UserID: userID, Name: "Phone", Role: "customer_user", TokenHash: hash, CreatedAt: time.Now()}
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, &d) }))
		return d.ID
	}
	a1 := create(ctxA, tenantA, userA, "hash-a1")
	create(ctxA, tenantA, userB, "hash-a2")
	b1 := create(ctxB, tenantB, userA, "hash-b1")

	// Other tenants' devices are invisible.
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		all, err := repo.List(ctx, "")
		require.NoError(t, err)
		assert.Len(t, all, 2)
		mine, err := repo.List(ctx, userA)
		require.NoError(t, err)
		require.Len(t, mine, 1)
		assert.Equal(t, a1, mine[0].ID)
		_, err = repo.FindByID(ctx, b1)
		assert.ErrorIs(t, err, iamDomain.ErrDeviceNotFound)
		found, err := repo.FindByTokenHashForUpdate(ctx, "hash-b1")
		require.NoError(t, err)
		assert.Nil(t, found)
		return nil
	}))

	// The public session finds it across tenants, revoke and touch stick.
	admin := tenant.WithSuperAdmin(context.Background())
	require.NoError(t, tenant.WithTenant(admin, db, func(ctx context.Context) error {
		d, err := repo.FindByTokenHashForUpdate(ctx, "hash-b1")
		require.NoError(t, err)
		require.NotNil(t, d)
		assert.Equal(t, tenantB, d.TenantID)
		return repo.TouchSession(ctx, d.ID, time.Now())
	}))
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		active, err := repo.ListActiveByUser(ctx, userA)
		require.NoError(t, err)
		require.Len(t, active, 1)
		require.NoError(t, repo.Revoke(ctx, a1, time.Now()))
		// Revoking another tenant's device does nothing.
		require.NoError(t, repo.Revoke(ctx, b1, time.Now()))
		active, err = repo.ListActiveByUser(ctx, userA)
		require.NoError(t, err)
		assert.Empty(t, active)
		return nil
	}))
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		d, err := repo.FindByID(ctx, b1)
		require.NoError(t, err)
		assert.Nil(t, d.RevokedAt)
		assert.NotNil(t, d.LastSeenAt)
		return nil
	}))
}

func TestDeviceAuthorizationRepo_Integration_FindUseAndForget(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewDeviceAuthorizationRepo(db)
	tenantID, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	user := uuid.NewString()

	mk := func(hash string, expires time.Time) {
		a := iamDomain.DeviceAuthorization{TenantID: tenantID, UserID: user, Role: "customer_user", DeviceName: "Phone",
			CodeHash: hash, CodeChallenge: "c", ExpiresAt: expires, CreatedAt: time.Now()}
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, &a) }))
	}
	mk("old", time.Now().Add(-time.Hour))
	mk("new", time.Now().Add(5*time.Minute))

	require.NoError(t, tenant.WithTenant(otherCtx, db, func(ctx context.Context) error {
		a, err := repo.FindByCodeHashForUpdate(ctx, "new")
		require.NoError(t, err)
		assert.Nil(t, a, "RLS hides another tenant's codes")
		return nil
	}))
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repo.DeleteExpired(ctx, user, time.Now())
	}))
	admin := tenant.WithSuperAdmin(context.Background())
	require.NoError(t, tenant.WithTenant(admin, db, func(ctx context.Context) error {
		old, err := repo.FindByCodeHashForUpdate(ctx, "old")
		require.NoError(t, err)
		assert.Nil(t, old)
		a, err := repo.FindByCodeHashForUpdate(ctx, "new")
		require.NoError(t, err)
		require.NotNil(t, a)
		require.NoError(t, repo.MarkUsed(ctx, a.ID, time.Now()))
		a, err = repo.FindByCodeHashForUpdate(ctx, "new")
		require.NoError(t, err)
		assert.NotNil(t, a.UsedAt)
		return nil
	}))
}
