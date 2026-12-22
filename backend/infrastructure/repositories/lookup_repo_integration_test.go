//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/lookups"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestLookupRepo_SettingsRoundTrip(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewLookupRepo()
	_, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.False(t, s.VIESEnabled)
		assert.False(t, s.KVKEnabled)
		assert.Equal(t, lookups.KVKProduction, s.KVKEnvironment)

		require.NoError(t, s.Update(true, true, lookups.KVKTest, now))
		s.SetKVKKey("sealed-key", now)
		require.NoError(t, repo.SaveSettings(ctx, s))

		got, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.True(t, got.VIESEnabled)
		assert.True(t, got.KVKEnabled)
		assert.Equal(t, lookups.KVKTest, got.KVKEnvironment)
		assert.Equal(t, "sealed-key", got.KVKKeyEncrypted)
		require.NotNil(t, got.KVKKeySetAt)
		assert.True(t, got.KVKKeySetAt.Equal(now))

		got.RemoveKVKKey(now)
		require.NoError(t, repo.SaveSettings(ctx, got))
		got, err = repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.Empty(t, got.KVKKeyEncrypted)
		assert.Nil(t, got.KVKKeySetAt)
		return nil
	}))
}

func TestLookupRepo_ChecksPerNumber(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewLookupRepo()
	tid, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)
	nl, _ := lookups.ParseVATNumber("NL123456782B01")
	de, _ := lookups.ParseVATNumber("DE123456789")

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, err := repo.GetCheck(ctx, nl.Number)
		assert.ErrorIs(t, err, lookups.ErrVATCheckNotFound)

		require.NoError(t, repo.SaveCheck(ctx, lookups.NewVATCheck(tid, nl, lookups.VIESAnswer{Valid: true, Name: "Example Shop B.V.", Address: "Voorbeeldstraat 1"}, now)))
		require.NoError(t, repo.SaveCheck(ctx, lookups.NewVATCheck(tid, de, lookups.VIESAnswer{Valid: false}, now)))

		// A later answer replaces the number's check.
		later := now.Add(time.Hour)
		require.NoError(t, repo.SaveCheck(ctx, lookups.NewVATCheck(tid, nl, lookups.VIESAnswer{Valid: false}, later)))
		got, err := repo.GetCheck(ctx, nl.Number)
		require.NoError(t, err)
		assert.False(t, got.Valid)
		assert.Empty(t, got.Name)
		assert.True(t, got.CheckedAt.Equal(later))

		all, err := repo.Checks(ctx, []string{nl.Number, de.Number, "BE0123456789"})
		require.NoError(t, err)
		assert.Len(t, all, 2)
		assert.Contains(t, all, de.Number)
		return nil
	}))

	// Another shop does not see them.
	require.NoError(t, tenant.WithTenant(otherCtx, gdb, func(ctx context.Context) error {
		all, err := repo.Checks(ctx, []string{nl.Number, de.Number})
		require.NoError(t, err)
		assert.Empty(t, all)
		return nil
	}))
}

func TestLookupRepo_DatabaseRefusesNameOnAnInvalidNumber(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewLookupRepo()
	tid, ctx := newTestTenant()
	nl, _ := lookups.ParseVATNumber("NL123456782B01")
	err := tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		c := lookups.NewVATCheck(tid, nl, lookups.VIESAnswer{Valid: false}, time.Now().UTC())
		c.Name = "should not be kept"
		return repo.SaveCheck(ctx, c)
	})
	assert.Error(t, err)
}

func TestLookupRepo_KVKWebsitePerShop(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewLookupRepo()
	_, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.False(t, s.KVKWebsiteEnabled, "off by default")
		s.SetKVKWebsite(true, now)
		require.NoError(t, repo.SaveSettings(ctx, s))
		got, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.True(t, got.KVKWebsiteEnabled)
		return nil
	}))
	require.NoError(t, tenant.WithTenant(otherCtx, gdb, func(ctx context.Context) error {
		got, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.False(t, got.KVKWebsiteEnabled, "another shop's switch is its own")
		return nil
	}))
}
