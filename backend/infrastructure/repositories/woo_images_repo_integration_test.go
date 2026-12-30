//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// seedProductMedia is a product with n images.
func seedProductMedia(t *testing.T, db *gorm.DB, ctx context.Context, n int) []string {
	t.Helper()
	var ids []string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		product := &pmsDomain.Product{TenantID: tenant.IDFromContext(ctx), Name: "Pão de queijo", Slug: "pao-de-queijo-" + now.Format("150405.000000"),
			Status: pmsDomain.ProductStatusActive, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewProductRepo(db).Create(ctx, product); err != nil {
			return err
		}
		for i := range n {
			m := &pmsDomain.Media{TenantID: tenant.IDFromContext(ctx), ProductID: &product.ID, URL: "https://img.example/p.jpg",
				Type: pmsDomain.MediaTypeImage, Position: i, CreatedAt: now}
			if err := repositories.NewMediaRepo(db).Attach(ctx, m); err != nil {
				return err
			}
			ids = append(ids, m.ID)
		}
		return nil
	}))
	return ids
}

// seedWooShop is a WooCommerce connection to storeURL.
func seedWooShop(t *testing.T, db *gorm.DB, ctx context.Context, storeURL string) string {
	t.Helper()
	var id string
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		now := time.Now()
		conn := &integrationsDomain.Connection{TenantID: tenant.IDFromContext(ctx), Provider: integrationsDomain.ProviderWooCommerce,
			StoreURL: integrationsDomain.StoreURL(storeURL), ConsumerKey: "ck", ConsumerSecretEncrypted: "enc",
			Status: integrationsDomain.StatusConnected, CreatedAt: now, UpdatedAt: now}
		if err := repositories.NewConnectionRepo(db).Create(ctx, conn); err != nil {
			return err
		}
		id = conn.ID
		return nil
	}))
	return id
}

// #389: the shop's image ids per connection and what each Woo product was
// last sent, kept per tenant.
func TestWooImagesRepo_Integration(t *testing.T) {
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	_, ctx := newTestTenant()
	_, other := newTestTenant()
	media := seedProductMedia(t, db, ctx, 2)
	one := seedWooShop(t, db, ctx, "https://one.example")
	two := seedWooShop(t, db, ctx, "https://two.example")
	repo := repositories.NewWooImagesRepo()
	in := func(ctx context.Context, fn func(context.Context) error) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, appDB, fn))
	}
	ids := func(ctx context.Context, conn string) map[string]int {
		var out map[string]int
		in(ctx, func(ctx context.Context) error {
			var err error
			out, err = repo.ImageIDs(ctx, conn, media)
			return err
		})
		return out
	}

	in(ctx, func(ctx context.Context) error {
		return repo.SaveImageIDs(ctx, one, map[string]int{media[0]: 31, media[1]: 32})
	})
	in(ctx, func(ctx context.Context) error { return repo.SaveImageIDs(ctx, one, map[string]int{media[0]: 41}) })
	assert.Equal(t, map[string]int{media[0]: 41, media[1]: 32}, ids(ctx, one), "a new id replaces the old")
	assert.Empty(t, ids(ctx, two), "never shared between connections")
	assert.Empty(t, ids(other, one), "nor tenants")

	in(ctx, func(ctx context.Context) error { return repo.ForgetImageIDs(ctx, one, media[:1]) })
	assert.Equal(t, map[string]int{media[1]: 32}, ids(ctx, one))

	sent := func(ctx context.Context, conn, external string) (string, bool) {
		var fingerprint string
		var found bool
		in(ctx, func(ctx context.Context) error {
			var err error
			fingerprint, found, err = repo.SentImages(ctx, conn, external)
			return err
		})
		return fingerprint, found
	}
	_, found := sent(ctx, one, "700")
	assert.False(t, found, "never sent")
	in(ctx, func(ctx context.Context) error { return repo.SaveSentImages(ctx, one, "700", "abc") })
	in(ctx, func(ctx context.Context) error { return repo.SaveSentImages(ctx, one, "700", "") })
	fingerprint, found := sent(ctx, one, "700")
	assert.True(t, found)
	assert.Equal(t, "", fingerprint, "sent without images is still sent")
	_, found = sent(other, one, "700")
	assert.False(t, found, "another tenant")

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		return repositories.NewMediaRepo(db).Delete(ctx, media[1])
	}))
	assert.Empty(t, ids(ctx, one), "a deleted media item takes its ids along")
}
