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

// #387: a shop's email look, its own only; none until it saves one.
func TestEmailLookRepo_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, other := newTestTenant()
	repo := repositories.NewEmailLookRepo()

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		l, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.Equal(t, mcDomain.EmailLook{TenantID: tenant.IDFromContext(ctx)}, l)
		require.NoError(t, repo.Save(ctx, mcDomain.EmailLook{Color: "#00a86b"}))
		require.NoError(t, repo.Save(ctx, mcDomain.EmailLook{Color: "#00a86b", LogoURL: "https://cdn.example/logo.png"}))
		l, err = repo.Get(ctx)
		require.NoError(t, err)
		assert.Equal(t, "#00a86b", l.Color)
		assert.Equal(t, "https://cdn.example/logo.png", l.LogoURL)
		require.NoError(t, repo.Save(ctx, mcDomain.EmailLook{}))
		l, err = repo.Get(ctx)
		require.NoError(t, err)
		assert.Empty(t, l.Color, "cleared")
		assert.Empty(t, l.LogoURL)
		return repo.Save(ctx, mcDomain.EmailLook{Color: "#123456"})
	}))
	require.NoError(t, tenant.WithTenant(other, db, func(ctx context.Context) error {
		l, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.Empty(t, l.Color, "another shop's look is not seen")
		return nil
	}))
	err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repo.Save(ctx, mcDomain.EmailLook{Color: "red"})
	})
	assert.Error(t, err, "the database refuses a colour that is not #rrggbb")
}
