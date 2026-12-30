//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// Two imports of one guest's orders take turns on the guest's email, so the
// second finds the customer the first made instead of making another (#384):
// the same address in any case waits, another address or shop does not.
func TestCustomerRepo_Integration_LockEmailMakesOneBuyerWait(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	shop, ctx := newTestTenant()
	other, _ := newTestTenant()
	repo := repositories.NewCustomerRepo(db)

	// waits tries the lock from its own connection, as another import would.
	waits := func(tenantID, email string) bool {
		fresh := tenant.WithTenantID(context.Background(), tenantID)
		err := tenant.WithTenant(fresh, db, func(ctx context.Context) error {
			tx, ok := txctx.FromContext(ctx)
			require.True(t, ok)
			if err := tx.Exec(`SET LOCAL lock_timeout = '200ms'`).Error; err != nil {
				return err
			}
			return repo.LockEmail(ctx, email)
		})
		return err != nil
	}

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repo.LockEmail(ctx, "Ana@Example.com"))
		assert.True(t, waits(shop, " ana@example.COM "), "same buyer, other spelling")
		assert.False(t, waits(shop, "bea@example.com"), "another buyer")
		assert.False(t, waits(other, "ana@example.com"), "another shop")
		return nil
	}))
	assert.False(t, waits(shop, "ana@example.com"), "free once the first import committed")
}
