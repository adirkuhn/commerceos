//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #344: email change requests are kept by their link's hash, listed per
// customer and open ones for staff, and keep their decisions.
func TestCustomerEmailChanges_Integration(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	tenantID, ctx := newTestTenant()
	customers := repositories.NewCustomerRepo(db)
	repo := repositories.NewCustomerEmailChangeRepo()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		c := &customersDomain.Customer{TenantID: tenantID, FirstName: "Ana", Email: "ana@old.example", DateCreated: now, DateModified: now}
		require.NoError(t, customers.Create(ctx, c))

		first, _, err := customersDomain.NewEmailChange(*c, "ana@one.example", "user-1", now.Add(-time.Hour))
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, &first))
		second, token, err := customersDomain.NewEmailChange(*c, "ana@two.example", "user-1", now)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, &second))

		found, err := repo.FindByTokenHash(ctx, customersDomain.HashEmailChangeToken(token))
		require.NoError(t, err)
		assert.Equal(t, second.ID, found.ID)
		assert.Equal(t, "ana@old.example", found.OldEmail)

		first.Cancel(now)
		require.NoError(t, repo.Save(ctx, &first))
		require.NoError(t, found.Confirm(now))
		require.NoError(t, found.Approve("user-2", now))
		require.NoError(t, repo.Save(ctx, found))

		got, err := repo.FindByID(ctx, second.ID)
		require.NoError(t, err)
		assert.Equal(t, customersDomain.EmailChangeApproved, got.Status)
		assert.Equal(t, "user-2", got.DecidedBy)
		assert.NotNil(t, got.ConfirmedAt)

		all, err := repo.ListByCustomer(ctx, c.ID)
		require.NoError(t, err)
		require.Len(t, all, 2)
		assert.Equal(t, second.ID, all[0].ID, "newest first")

		third, _, err := customersDomain.NewEmailChange(*c, "ana@three.example", "user-1", now)
		require.NoError(t, err)
		require.NoError(t, repo.Create(ctx, &third))
		open, err := repo.ListOpen(ctx)
		require.NoError(t, err)
		require.Len(t, open, 1)
		assert.Equal(t, third.ID, open[0].ID)

		_, err = repo.FindByTokenHash(ctx, customersDomain.HashEmailChangeToken("nope"))
		assert.ErrorIs(t, err, customersDomain.ErrEmailChangeNotFound)
		return nil
	}))
}
