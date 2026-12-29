//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apikeysDomain "github.com/adirkuhn/commerceos/domain/apikeys"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #344: a key keeps its kind, and resolves with it; keys made without one
// are storefront keys.
func TestAPIKeyKinds_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	repo := repositories.NewAPIKeyRepo(db)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, &apikeysDomain.APIKey{TenantID: tenantID, Name: "Shop server", KeyHash: "hash-server-" + tenantID, Kind: apikeysDomain.KindServer}))
		require.NoError(t, repo.Create(ctx, &apikeysDomain.APIKey{TenantID: tenantID, Name: "Woo", KeyHash: "hash-woo-" + tenantID}))
		keys, err := repo.ListByTenant(ctx)
		require.NoError(t, err)
		kinds := map[string]apikeysDomain.Kind{}
		for _, k := range keys {
			kinds[k.Name] = k.Kind
		}
		assert.Equal(t, map[string]apikeysDomain.Kind{"Shop server": apikeysDomain.KindServer, "Woo": apikeysDomain.KindStorefront}, kinds)
		return nil
	}))
	var resolved apikeysDomain.ResolvedAPIKey
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		var err error
		resolved, err = repo.FindActiveTenantIDByHash(ctx, "hash-server-"+tenantID)
		return err
	}))
	assert.Equal(t, apikeysDomain.KindServer, resolved.Kind)
	assert.Equal(t, tenantID, resolved.TenantID)
}
