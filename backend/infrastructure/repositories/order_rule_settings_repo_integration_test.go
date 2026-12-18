//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/workflows"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production.
func TestOrderRuleSettings_Integration(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewOrderRuleRepo(db)
	_, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	inA(func(ctx context.Context) error {
		got, err := repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, workflows.RuleSettings{}, got, "never saved: none")

		settings, err := workflows.NewRuleSettings("Kassaverkoop")
		require.NoError(t, err)
		require.NoError(t, repo.SaveRuleSettings(ctx, settings))
		got, err = repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, "Kassaverkoop", got.WalkInName)

		// Saved again: replaced.
		require.NoError(t, repo.SaveRuleSettings(ctx, workflows.RuleSettings{}))
		got, err = repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, "", got.WalkInName)
		return repo.SaveRuleSettings(ctx, settings)
	})

	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		got, err := repo.RuleSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, "", got.WalkInName, "the other shop's settings are invisible")
		return nil
	}))
}
