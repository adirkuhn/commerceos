//go:build integration

package repositories_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production.
func TestOrderDraftRepo_Integration_CRUDAndIsolation(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewOrderDraftRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	older, err := omsDomain.NewOrderDraft(tenantA, "user-1", json.RawMessage(`{"customer_note":"first"}`), now.Add(-time.Hour))
	require.NoError(t, err)
	newer, err := omsDomain.NewOrderDraft(tenantA, "user-1", json.RawMessage(`{"billing":{"company":"Example Shop B.V."}}`), now)
	require.NoError(t, err)
	other, err := omsDomain.NewOrderDraft(tenantB, "user-2", json.RawMessage(`{}`), now)
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, older))
		return repo.Create(ctx, newer)
	}))
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return repo.Create(ctx, other) }))

	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		got, err := repo.FindByID(ctx, newer.ID)
		require.NoError(t, err)
		assert.JSONEq(t, `{"billing":{"company":"Example Shop B.V."}}`, string(got.Content))
		assert.Equal(t, "user-1", got.CreatedBy)
		assert.True(t, now.Equal(got.UpdatedAt))

		list, err := repo.List(ctx, 50)
		require.NoError(t, err)
		require.Len(t, list, 2, "the other shop's draft is invisible")
		assert.Equal(t, newer.ID, list[0].ID, "newest change first")

		require.NoError(t, older.Revise(json.RawMessage(`{"customer_note":"second"}`), now.Add(time.Minute)))
		require.NoError(t, repo.Update(ctx, older))
		list, err = repo.List(ctx, 1)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, older.ID, list[0].ID)
		assert.JSONEq(t, `{"customer_note":"second"}`, string(list[0].Content))

		_, err = repo.FindByID(ctx, other.ID)
		assert.ErrorIs(t, err, omsDomain.ErrDraftNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, other.ID), omsDomain.ErrDraftNotFound)
		require.NoError(t, repo.Delete(ctx, older.ID))
		assert.ErrorIs(t, repo.Delete(ctx, older.ID), omsDomain.ErrDraftNotFound)
		missing := *older
		assert.ErrorIs(t, repo.Update(ctx, &missing), omsDomain.ErrDraftNotFound)
		return nil
	}))
}
