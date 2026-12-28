//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #329: a provider account's payout sync, saved, updated, listed for the
// job and deleted; another shop never sees it (as commerceos_app).
func TestPayoutSyncRepo_Integration(t *testing.T) {
	t.Parallel()
	superDB, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewBankingRepo(db)
	tidA, ctxA := newTestTenant()
	_, ctxB := newTestTenant()
	var accountID, connID string
	require.NoError(t, tenant.WithTenant(ctxA, superDB, func(ctx context.Context) error {
		raw := func(q string, out any, args ...any) { require.NoError(t, tx(ctx).Raw(q, args...).Scan(out).Error) }
		raw(`INSERT INTO financial_accounts (tenant_id, name, kind, provider, currency) VALUES (?, 'Card payments', 'payment_provider', 'stripe', 'EUR') RETURNING id`, &accountID, tidA)
		raw(`INSERT INTO integration_connections (tenant_id, provider, store_url, consumer_key, consumer_secret_encrypted, status)
			VALUES (?, 'stripe', '', 'pk_test', 'enc', 'connected') RETURNING id`, &connID, tidA)
		return nil
	}))
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	s := banking.PayoutSync{TenantID: tidA, AccountID: accountID, ConnectionID: connID, SyncFrom: from}
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error { return repo.SavePayoutSync(ctx, &s) }))
	require.NotEmpty(t, s.ID)

	now := time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
	s.Started("frr_1", from, now)
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error { return repo.SavePayoutSync(ctx, &s) }))
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		got, err := repo.GetPayoutSync(ctx, accountID)
		require.NoError(t, err)
		assert.Equal(t, s.ID, got.ID, "the same sync, updated")
		assert.Equal(t, "frr_1", got.PendingRunID)
		assert.True(t, got.PendingTo.Equal(now))
		assert.Equal(t, from, got.SyncFrom)
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		_, err := repo.GetPayoutSync(ctx, accountID)
		assert.ErrorIs(t, err, banking.ErrPayoutSyncNotFound, "another shop")
		all, err := repo.ListPayoutSyncs(ctx)
		require.NoError(t, err)
		assert.Empty(t, all)
		return nil
	}))
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), db, func(ctx context.Context) error {
		all, err := repo.ListPayoutSyncs(ctx)
		require.NoError(t, err)
		ids := map[string]bool{}
		for _, x := range all {
			ids[x.ID] = true
		}
		assert.True(t, ids[s.ID], "the job sees every shop's")
		return nil
	}))
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		require.NoError(t, repo.DeletePayoutSync(ctx, accountID))
		assert.ErrorIs(t, repo.DeletePayoutSync(ctx, accountID), banking.ErrPayoutSyncNotFound)
		return nil
	}))
}
