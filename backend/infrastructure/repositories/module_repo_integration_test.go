//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestModuleRepo_NoChoicesYet(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewModuleRepo(db)
	_, ctx := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		got, err := repo.Choices(ctx)
		require.NoError(t, err)
		assert.Empty(t, got)
		return nil
	}))
}

func TestModuleRepo_SetChoiceThenChange(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	repo := repositories.NewModuleRepo(db)
	_, ctx := newTestTenant()
	now := time.Now().UTC()

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repo.SetChoice(ctx, settingsDomain.ModuleMarketing, false, now))
		require.NoError(t, repo.SetChoice(ctx, settingsDomain.ModuleAssistant, true, now))
		require.NoError(t, repo.SetChoice(ctx, settingsDomain.ModuleMarketing, true, now.Add(time.Minute)))
		got, err := repo.Choices(ctx)
		require.NoError(t, err)
		assert.Equal(t, map[settingsDomain.Module]bool{settingsDomain.ModuleMarketing: true, settingsDomain.ModuleAssistant: true}, got)
		return nil
	}))
}

func TestModuleRepo_TenantsCannotSeeEachOther(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewModuleRepo(db)
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()

	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		return repo.SetChoice(ctx, settingsDomain.ModuleReports, false, time.Now())
	}))
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		got, err := repo.Choices(ctx)
		require.NoError(t, err)
		assert.Empty(t, got, "RLS must hide another tenant's modules")
		return nil
	}))
}
