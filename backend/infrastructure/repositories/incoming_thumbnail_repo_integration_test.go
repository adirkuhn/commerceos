//go:build integration

package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

func TestIncomingThumbnails_KeptPerFileAndForgottenWithTheLastFile(t *testing.T) {
	t.Parallel()
	gdb := newIntegrationDB(t)
	repo := repositories.NewIncomingDocumentRepo(gdb)
	tenantID, ctx := newTestTenant()
	sha := strings.Repeat("ab", 32)
	var docID, attID string

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		now := time.Now().UTC()
		d := &incoming.Document{TenantID: tenantID, Kind: incoming.Receipt, Status: incoming.Draft, Currency: "EUR", CreatedAt: now, UpdatedAt: now}
		require.NoError(t, repo.Create(ctx, d))
		a := &incoming.Attachment{DocumentID: d.ID, FileName: "receipt.jpg", ContentType: "image/jpeg", SizeBytes: 5, SHA256: sha, URL: "mem://receipt", CreatedAt: now}
		require.NoError(t, repo.AddAttachment(ctx, a))
		docID, attID = d.ID, a.ID

		_, found, err := repo.Thumbnail(ctx, sha)
		require.NoError(t, err)
		assert.False(t, found)

		saved, err := repo.SaveThumbnail(ctx, sha, "mem://thumb-1", "")
		require.NoError(t, err)
		assert.True(t, saved)
		saved, err = repo.SaveThumbnail(ctx, sha, "mem://thumb-2", "")
		require.NoError(t, err)
		assert.False(t, saved, "one was saved first")

		url, found, err := repo.Thumbnail(ctx, sha)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, "mem://thumb-1", url)

		saved, err = repo.SaveThumbnail(ctx, sha, "mem://thumb-3", "mem://other")
		require.NoError(t, err)
		assert.False(t, saved, "replaces only the one it read")
		saved, err = repo.SaveThumbnail(ctx, sha, "mem://thumb-3", "mem://thumb-1")
		require.NoError(t, err)
		assert.True(t, saved)

		urls, err := repo.ForgetThumbnails(ctx, []string{sha})
		require.NoError(t, err)
		assert.Empty(t, urls, "the document still has the file")
		return nil
	}))

	_, other := newTestTenant()
	require.NoError(t, tenant.WithTenant(other, gdb, func(ctx context.Context) error {
		_, found, err := repo.Thumbnail(ctx, sha)
		require.NoError(t, err)
		assert.False(t, found, "another shop does not see it")
		return nil
	}))

	require.NoError(t, tenant.WithTenant(ctx, gdb, func(ctx context.Context) error {
		require.NoError(t, repo.DeleteAttachment(ctx, docID, attID))
		urls, err := repo.ForgetThumbnails(ctx, []string{sha})
		require.NoError(t, err)
		assert.Equal(t, []string{"mem://thumb-3"}, urls)
		_, found, err := repo.Thumbnail(ctx, sha)
		require.NoError(t, err)
		assert.False(t, found)
		return nil
	}))
}
