//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// TestDeliverySettingsRepo_Integration covers: nothing saved reads nil, an
// upsert round-trips and updates in place, and another tenant never sees
// it (read as the RLS-bound app role).
func TestDeliverySettingsRepo_Integration(t *testing.T) {
	t.Parallel()
	_, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	repo := repositories.NewDeliverySettingsRepo(appDB)
	tenantID, ctx := newTestTenant()
	_, otherCtx := newTestTenant()

	get := func(ctx context.Context) *deliveriesDomain.Settings {
		t.Helper()
		var s *deliveriesDomain.Settings
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
			var err error
			s, err = repo.Get(ctx)
			return err
		}))
		return s
	}
	save := func(s deliveriesDomain.Settings) {
		t.Helper()
		s.UpdatedAt = time.Now()
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error { return repo.Upsert(ctx, &s) }))
	}

	assert.Nil(t, get(ctx), "nothing saved yet")

	save(deliveriesDomain.NewSettings(tenantID, []string{"cb_frozen_delivery"}, []string{"cat-1", "cat-2"}))
	got := get(ctx)
	require.NotNil(t, got)
	assert.Equal(t, omsDomain.OwnDeliveryMethods{"cb_frozen_delivery"}, got.OwnDeliveryMethods)
	assert.Equal(t, []string{"cat-1", "cat-2"}, got.ColdChainCategoryIDs)

	save(deliveriesDomain.NewSettings(tenantID, nil, []string{"cat-2"}))
	got = get(ctx)
	assert.Empty(t, got.OwnDeliveryMethods, "cleared in place")
	assert.NotNil(t, got.OwnDeliveryMethods)
	assert.Equal(t, []string{"cat-2"}, got.ColdChainCategoryIDs)

	assert.Nil(t, get(otherCtx), "another tenant never sees it")
}
