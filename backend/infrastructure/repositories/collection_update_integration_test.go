//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcollections "github.com/adirkuhn/commerceos/application/collections"
	"github.com/adirkuhn/commerceos/domain/collections"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// productsFail is the real collection repo whose product write fails, as a
// database error after the settings were written would.
type productsFail struct{ *repositories.CollectionRepo }

func (productsFail) SetManualProducts(context.Context, string, []string) error {
	return errors.New("products write failed")
}

// #243: saving a manual collection's settings and products is one
// transaction: both are saved, or neither.
func TestCollectionUpdate_Integration_detailsAndProductsTogether(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	f := seedCatalog(t, ctx, db)
	repo := repositories.NewCollectionRepo(db)
	deps := appcollections.Deps{DB: db, Repo: repo, Outbox: repositories.NewOutboxRepository(db), Now: time.Now}

	c, err := appcollections.NewCreateCollectionUseCase(deps).Execute(ctx,
		collections.Draft{Name: "Picks", Slug: "picks", Type: collections.TypeManual, Sort: collections.SortManual}, []string{f.red})
	require.NoError(t, err)

	stored := func() (collections.Collection, []string) {
		var got *collections.Collection
		var ids []string
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			if got, err = repo.FindByID(ctx, c.ID); err != nil {
				return err
			}
			ids, err = repo.ManualProducts(ctx, c.ID)
			return err
		}))
		return *got, ids
	}

	renamed := collections.Draft{Name: "Top picks", Slug: "picks", Type: collections.TypeManual, Sort: collections.SortManual}
	failing := deps
	failing.Repo = productsFail{repo}
	_, err = appcollections.NewUpdateCollectionUseCase(failing).Execute(ctx, c.ID, renamed, []string{f.cap, f.blue})
	require.Error(t, err)
	got, ids := stored()
	assert.Equal(t, "Picks", got.Name, "a failed products write leaves the settings unsaved too")
	assert.Equal(t, []string{f.red}, ids)

	_, err = appcollections.NewUpdateCollectionUseCase(deps).Execute(ctx, c.ID, renamed, []string{f.cap, f.blue})
	require.NoError(t, err)
	got, ids = stored()
	assert.Equal(t, "Top picks", got.Name)
	assert.Equal(t, []string{f.cap, f.blue}, ids)
}
