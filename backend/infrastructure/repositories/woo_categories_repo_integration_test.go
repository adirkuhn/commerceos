//go:build integration

package repositories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// #402: the category last sent to a Woo product, per shop, as the RLS-bound
// app role; another tenant sees none of it.
func TestWooCategoriesRepo_Integration_rememberTheCategorySentPerShop(t *testing.T) {
	t.Parallel()
	db, superDSN := newIntegrationDBAndDSN(t)
	appDB := newAppRoleDB(t, superDSN)
	_, ctx := newTestTenant()
	_, other := newTestTenant()
	one := seedWooShop(t, db, ctx, "https://one.example")
	two := seedWooShop(t, db, ctx, "https://two.example")
	repo := repositories.NewWooCategoriesRepo()

	sent := func(ctx context.Context, conn, product string) (string, bool) {
		t.Helper()
		var id string
		var found bool
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
			var err error
			id, found, err = repo.SentCategory(ctx, conn, product)
			return err
		}))
		return id, found
	}
	save := func(conn, product, category string) {
		t.Helper()
		require.NoError(t, tenant.WithTenant(ctx, appDB, func(ctx context.Context) error {
			return repo.SaveSentCategory(ctx, conn, product, category)
		}))
	}

	_, found := sent(ctx, one, "700")
	assert.False(t, found, "nothing recorded yet")

	save(one, "700", "15")
	save(two, "700", "")
	id, found := sent(ctx, one, "700")
	assert.True(t, found)
	assert.Equal(t, "15", id)
	id, found = sent(ctx, two, "700")
	assert.True(t, found, "sent without a category is recorded too")
	assert.Equal(t, "", id)

	save(one, "700", "22")
	id, _ = sent(ctx, one, "700")
	assert.Equal(t, "22", id, "the latest one wins")

	_, found = sent(other, one, "700")
	assert.False(t, found, "another tenant sees nothing")

	require.Error(t, repo.SaveSentCategory(context.Background(), one, "700", "1"), "outside a transaction")
}
