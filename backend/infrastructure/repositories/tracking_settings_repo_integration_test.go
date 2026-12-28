//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #343: WooCommerce orders get no parcel messages until the shop says so.
func TestTrackingSettingsRepo_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewTrackingSettingsRepo()
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		s, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.False(t, s.WooCommerce)
		assert.False(t, s.WooCommerceRefunds)
		require.NoError(t, repo.Save(ctx, mcDomain.TrackingSettings{WooCommerce: true}))
		require.NoError(t, repo.Save(ctx, mcDomain.TrackingSettings{WooCommerce: true, WooCommerceRefunds: true}))
		s, err = repo.Get(ctx)
		require.NoError(t, err)
		assert.True(t, s.WooCommerce)
		assert.True(t, s.WooCommerceRefunds, "#342")
		return nil
	}))
}
