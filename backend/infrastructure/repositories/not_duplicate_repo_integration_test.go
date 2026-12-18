//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestNotDuplicateRepo_KeepsPairsOncePerShop(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewNotDuplicateRepo()
	_, ctx := newTestTenant()
	a, b := idgen.NewV4(), idgen.NewV4()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, repo.MarkNotDuplicate(ctx, dedupe.EntityIncomingDocument, dedupe.Pair{A: b, B: a}))
		require.NoError(t, repo.MarkNotDuplicate(ctx, dedupe.EntityIncomingDocument, dedupe.PairOf(a, b)), "again changes nothing")

		got, err := repo.NotDuplicates(ctx, dedupe.EntityIncomingDocument)
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.True(t, got.Has(a, b))
		return nil
	}))

	_, other := newTestTenant()
	require.NoError(t, tenant.WithTenant(other, gdb, func(ctx context.Context) error {
		got, err := repo.NotDuplicates(ctx, dedupe.EntityIncomingDocument)
		require.NoError(t, err)
		assert.Empty(t, got, "another shop does not see them")
		return nil
	}))
}
