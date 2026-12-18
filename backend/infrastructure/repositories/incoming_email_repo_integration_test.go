//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestIncomingEmail_AMailIsKeptOnceAndShownOnItsDocuments(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)
	key := strings.Repeat("a", 64)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		e := incoming.NewEmail(tenantID, key, "Jan Voorbeeld <jan@example.com>", "Invoice 17", now, now)
		require.NoError(t, repo.CreateEmail(ctx, &e))
		require.NotEmpty(t, e.ID)

		again := incoming.NewEmail(tenantID, key, "x", "y", now, now)
		assert.ErrorIs(t, repo.CreateEmail(ctx, &again), incoming.ErrEmailAlreadyAdded)

		d := &incoming.Document{TenantID: tenantID, Kind: incoming.PurchaseInvoice, Status: incoming.Draft, Currency: "EUR", Email: &e, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, d))

		got, err := repo.Get(ctx, d.ID)
		require.NoError(t, err)
		require.NotNil(t, got.Email)
		assert.Equal(t, "Invoice 17", got.Email.Subject)
		assert.Equal(t, "Jan Voorbeeld <jan@example.com>", got.Email.From)
		assert.Equal(t, now, *got.Email.ReceivedAt)

		got.Reference = "F-17"
		require.NoError(t, repo.Update(ctx, got))
		got, err = repo.Get(ctx, d.ID)
		require.NoError(t, err)
		assert.NotNil(t, got.Email, "saving the draft keeps its mail")
		return nil
	}))

	_, other := newTestTenant()
	require.NoError(t, tenant.WithTenant(other, gdb, func(ctx context.Context) error {
		e := incoming.NewEmail(tenant.IDFromContext(ctx), key, "", "", time.Time{}, now)
		assert.NoError(t, repo.CreateEmail(ctx, &e), "another shop may get the same mail")
		return nil
	}))
}

func TestIncomingMailboxRepo(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingMailboxRepo(gdb)
	tenantID, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		_, err := repo.Get(ctx)
		assert.ErrorIs(t, err, emailin.ErrNotFound)

		m := &emailin.Mailbox{TenantID: tenantID, Enabled: true, Host: "imap.example.com", Port: 993, Security: emailin.SecurityTLS,
			Username: "docs@example.com", PasswordEncrypted: "enc", Folder: "INBOX", ProcessedFolder: "Done", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Save(ctx, m))
		m.Port = 994
		require.NoError(t, repo.Save(ctx, m))

		got, err := repo.Get(ctx)
		require.NoError(t, err)
		assert.Equal(t, 994, got.Port)
		assert.Equal(t, "Done", got.ProcessedFolder)

		state := *got
		state.Host = "changed.example.com"
		state.Failed(now, "EMAIL_IN_LOGIN_FAILED")
		require.NoError(t, repo.SaveState(ctx, state))
		got, err = repo.Get(ctx)
		require.NoError(t, err)
		assert.Equal(t, "imap.example.com", got.Host, "a check never changes the settings")
		assert.Equal(t, 1, got.Failures)
		assert.Equal(t, "EMAIL_IN_LOGIN_FAILED", got.LastErrorCode)
		assert.Equal(t, now.Add(5*time.Minute), *got.NextAttemptAt)
		return nil
	}))

	require.NoError(t, tenant.WithTenant(tenant.WithSuperAdmin(context.Background()), gdb, func(ctx context.Context) error {
		due, err := repo.ListDue(ctx, now)
		require.NoError(t, err)
		for _, m := range due {
			assert.NotEqual(t, tenantID, m.TenantID, "not due while it waits")
		}
		due, err = repo.ListDue(ctx, now.Add(5*time.Minute))
		require.NoError(t, err)
		found := false
		for _, m := range due {
			found = found || m.TenantID == tenantID
		}
		assert.True(t, found, "due once the wait is over")
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, repo.Delete(ctx))
		assert.ErrorIs(t, repo.Delete(ctx), emailin.ErrNotFound)
		return nil
	}))
}
