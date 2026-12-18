//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestBankConnectionRepo_ConsentLinkSyncAndDelete(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	accounts := repositories.NewBankingRepo(gdb)
	repo := repositories.NewBankConnectionRepo()
	tid, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		a := bankAccount(t, ctx, accounts, tid, banking.AccountInput{Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true})
		c, err := banking.NewConsentConnection(tid, "NL", "Example Bank", "hash-1", now)
		require.NoError(t, err)
		require.NoError(t, repo.CreateConnection(ctx, c))
		require.NotEmpty(t, c.ID)

		found, err := repo.ConnectionByState(ctx, "hash-1")
		require.NoError(t, err)
		assert.Equal(t, c.ID, found.ID)
		_, err = repo.ConnectionByState(ctx, "other")
		assert.ErrorIs(t, err, banking.ErrConnectionStateUnknown)

		c.Authorised("session-1", now.AddDate(0, 0, 90), now)
		require.NoError(t, repo.SaveConnection(ctx, c))
		require.NoError(t, repo.LinkAccount(ctx, c.ID, banking.LinkedAccount{AccountID: a.ID, ExternalID: "ext-1"}))

		other, _ := banking.NewKeyConnection(tid, "sealed", now)
		require.NoError(t, repo.CreateConnection(ctx, other))
		assert.ErrorIs(t, repo.LinkAccount(ctx, other.ID, banking.LinkedAccount{AccountID: a.ID, ExternalID: "x"}), banking.ErrConnectionAccountTaken)

		require.NoError(t, repo.MarkSynced(ctx, c.ID, a.ID, now))
		got, err := repo.GetConnection(ctx, c.ID)
		require.NoError(t, err)
		assert.Equal(t, "session-1", got.SessionID)
		assert.Empty(t, got.StateHash)
		require.Len(t, got.Accounts, 1)
		assert.Equal(t, a.ID, got.Accounts[0].AccountID)
		require.NotNil(t, got.Accounts[0].SyncedAt)
		assert.True(t, got.Accounts[0].SyncedAt.Equal(now))

		// What a connection fetches is stored as an "api" import.
		ts, err := banking.FromFeed(*a, []bankfeed.Transaction{{ExternalID: "tx-1", BookingDate: now, AmountMinor: 1000, Currency: "EUR"}}, now)
		require.NoError(t, err)
		imp := &banking.Import{TenantID: tid, AccountID: a.ID, Format: "api", CreatedAt: now}
		added, err := accounts.AddImported(ctx, imp, ts, nil)
		require.NoError(t, err)
		assert.Len(t, added, 1)
		assert.Equal(t, banking.SourceAPI, added[0].Source)

		list, err := repo.ListConnections(ctx)
		require.NoError(t, err)
		assert.Len(t, list, 2)

		require.NoError(t, repo.UnlinkAccount(ctx, c.ID, a.ID))
		require.NoError(t, repo.DeleteConnection(ctx, c.ID))
		_, err = repo.GetConnection(ctx, c.ID)
		assert.ErrorIs(t, err, banking.ErrConnectionNotFound)
		return nil
	}))
}

func TestBankConnectionRepo_ListAllCrossesShopsWithPending(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankConnectionRepo()
	tid, ctx := newTestTenant()
	now := time.Now().UTC()
	var pendingID string

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		pending, _ := banking.NewConsentConnection(tid, "NL", "Example Bank", "hash-2", now)
		require.NoError(t, repo.CreateConnection(ctx, pending))
		pendingID = pending.ID
		key, _ := banking.NewKeyConnection(tid, "sealed", now)
		return repo.CreateConnection(ctx, key)
	}))

	var all []banking.Connection
	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), gdb, func(ctx context.Context) error {
		var err error
		all, err = repo.ListAll(ctx)
		return err
	}))
	var mine []banking.Connection
	var pending *banking.Connection
	for i, c := range all {
		if c.TenantID == tid {
			mine = append(mine, c)
		}
		if c.ID == pendingID {
			pending = &all[i]
		}
	}
	require.Len(t, mine, 2)
	// Both were made at the same instant, so their order is the ids':
	// find the pending one by its id, not by its place.
	require.NotNil(t, pending, "a consent still being given is listed too, so it can be cleared away")
	assert.Equal(t, banking.ConnectionPending, pending.Status(now))
	assert.False(t, pending.Due(now), "but not synced")
}

func TestBankConnectionRepo_Offers(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankConnectionRepo()
	tid, ctx := newTestTenant()
	now := time.Now().UTC()

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		c, _ := banking.NewKeyConnection(tid, "sealed", now)
		require.NoError(t, repo.CreateConnection(ctx, c))
		offers := c.Offer([]bankfeed.Account{{ExternalID: "b", Name: "Savings", IBAN: "NL91ABNA0417164300", Currency: "EUR"}, {ExternalID: "a", Name: "Current", Currency: "USD"}})
		require.NoError(t, repo.SaveOffers(ctx, c.ID, offers))

		got, err := repo.GetConnection(ctx, c.ID)
		require.NoError(t, err)
		require.Len(t, got.Offers, 2)
		assert.Equal(t, banking.OfferedAccount{ExternalID: "a", Name: "Current", Currency: "USD"}, got.Offers[0])
		assert.Equal(t, banking.ConnectionChooseAccounts, got.Status(now))

		require.NoError(t, repo.SaveOffers(ctx, c.ID, nil))
		got, err = repo.GetConnection(ctx, c.ID)
		require.NoError(t, err)
		assert.Empty(t, got.Offers)
		require.NoError(t, repo.SaveOffers(ctx, c.ID, offers[:1]))
		require.NoError(t, repo.DeleteConnection(ctx, c.ID), "offers go with their connection")
		return nil
	}))
}

func TestBankConnectionRepo_SettingsPerShop(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankConnectionRepo()
	tid, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		s, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, tid, s.TenantID)
		assert.False(t, s.Enabled, "off until the shop saves its settings")

		assert.Equal(t, banking.DefaultCleanupDays, s.CleanupAfterDays)
		require.NoError(t, s.Update(true, "0b1f6c1e-2f0a-4c55-9a7e-3d1c2b4a5e6f", 12, now))
		s.SetEnableBankingKey("sealed", now)
		require.NoError(t, repo.SaveSettings(ctx, s))

		got, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.True(t, got.Enabled)
		assert.Equal(t, 12, got.CleanupAfterDays)
		assert.True(t, got.ReadyForEnableBanking())
		require.NotNil(t, got.EnableBankingKeySetAt)
		assert.True(t, got.EnableBankingKeySetAt.Equal(now))

		got.RemoveEnableBankingKey(now)
		require.NoError(t, repo.SaveSettings(ctx, got))
		again, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.Equal(t, "", again.EnableBankingKeyEncrypted)
		assert.Nil(t, again.EnableBankingKeySetAt)
		return nil
	}))

	require.NoError(t, tenant.WithTenant(otherCtx, gdb, func(ctx context.Context) error {
		s, err := repo.GetSettings(ctx)
		require.NoError(t, err)
		assert.False(t, s.Enabled, "another shop's settings are its own")
		return nil
	}))
}

func TestBankConnectionRepo_SigningKey(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewBankConnectionRepo()
	tid, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		c, err := banking.NewSigningKeyConnection(tid, "sealed-signing", now)
		require.NoError(t, err)
		require.NoError(t, repo.CreateConnection(ctx, c), "a Revolut connection may wait for its API key")
		got, err := repo.GetConnection(ctx, c.ID)
		require.NoError(t, err)
		assert.Equal(t, "sealed-signing", got.SigningKeyEncrypted)
		assert.Empty(t, got.KeyEncrypted)
		assert.Equal(t, banking.ConnectionPending, got.Status(now))

		require.NoError(t, got.ReplaceKey("sealed-key", now))
		require.NoError(t, got.SetSigningKey("sealed-signing-2", now))
		require.NoError(t, repo.SaveConnection(ctx, got))
		got, err = repo.GetConnection(ctx, c.ID)
		require.NoError(t, err)
		assert.Equal(t, "sealed-key", got.KeyEncrypted)
		assert.Equal(t, "sealed-signing-2", got.SigningKeyEncrypted)

		require.NoError(t, got.RemoveSigningKey(now))
		require.NoError(t, repo.SaveConnection(ctx, got))
		got, err = repo.GetConnection(ctx, c.ID)
		require.NoError(t, err)
		assert.Empty(t, got.SigningKeyEncrypted)
		return nil
	}))
}
