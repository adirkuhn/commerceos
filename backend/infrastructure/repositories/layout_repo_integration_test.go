//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/layouts"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Runs as commerceos_app so RLS applies, like production.
func TestLayoutRepo_Integration(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewLayoutRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	presets := layouts.Presets()
	classic, err := layouts.New(tenantA, presets[0], now)
	require.NoError(t, err)
	withLogo := presets[1]
	withLogo.Logo = &layouts.Logo{ContentType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}
	modern, err := layouts.New(tenantA, withLogo, now)
	require.NoError(t, err)
	other, err := layouts.New(tenantB, presets[2], now)
	require.NoError(t, err)
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	inA(func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, classic))
		require.NoError(t, repo.Create(ctx, modern))
		return repo.SetDefault(ctx, classic.ID)
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, other))
		return repo.SetDefault(ctx, other.ID)
	}))

	inA(func(ctx context.Context) error {
		list, err := repo.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 2, "the other shop's layout is invisible")
		assert.Equal(t, classic.ID, list[0].ID, "the default first")
		assert.True(t, list[0].IsDefault)

		got, err := repo.Get(ctx, modern.ID)
		require.NoError(t, err)
		assert.Equal(t, withLogo.Logo, got.Logo)
		assert.Equal(t, "#0f766e", got.AccentColor)

		require.NoError(t, repo.SetDefault(ctx, modern.ID))
		list, err = repo.List(ctx)
		require.NoError(t, err)
		assert.Equal(t, modern.ID, list[0].ID)
		assert.False(t, list[1].IsDefault, "one default per shop")

		in := presets[1]
		in.Name, in.Logo = "Modern without logo", nil
		require.NoError(t, modern.Revise(in, now.Add(time.Minute)))
		require.NoError(t, repo.Update(ctx, modern))
		got, err = repo.Get(ctx, modern.ID)
		require.NoError(t, err)
		assert.Nil(t, got.Logo)
		assert.Equal(t, "Modern without logo", got.Name)
		assert.True(t, got.IsDefault, "updating keeps the default mark")

		_, err = repo.Get(ctx, other.ID)
		assert.ErrorIs(t, err, layouts.ErrNotFound)
		assert.ErrorIs(t, repo.SetDefault(ctx, other.ID), layouts.ErrNotFound)
		require.NoError(t, repo.Delete(ctx, classic.ID))
		assert.ErrorIs(t, repo.Delete(ctx, classic.ID), layouts.ErrNotFound)
		return nil
	})
}

// A document takes only its own shop's layout, and falls back to the
// default when its layout is deleted.
func TestLayoutRepo_Integration_aDocumentsLayout(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	layoutsRepo, quotesRepo := repositories.NewLayoutRepo(db), repositories.NewQuoteRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	mine, err := layouts.New(tenantA, layouts.Presets()[0], now)
	require.NoError(t, err)
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error { return layoutsRepo.Create(ctx, mine) }))

	theirs := newQuote(t, tenantB, "Other shop")
	theirs.LayoutID = &mine.ID
	err = tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return quotesRepo.Create(ctx, theirs) })
	assert.ErrorIs(t, err, layouts.ErrNotFound, "another shop's layout")

	q := newQuote(t, tenantA, "Mine")
	q.LayoutID = &mine.ID
	require.NoError(t, tenant.WithTenant(ctxA, db, func(ctx context.Context) error {
		require.NoError(t, quotesRepo.Create(ctx, q))
		require.NoError(t, layoutsRepo.Delete(ctx, mine.ID))
		got, err := quotesRepo.FindByID(ctx, q.ID)
		require.NoError(t, err)
		assert.Nil(t, got.LayoutID, "back on the default")
		return nil
	}))
}

func TestLayoutRepo_Integration_printOptions(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewLayoutRepo(db)
	tenantID, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	in := layouts.Presets()[1]
	in.LogoSide, in.LogoSize, in.TextSize = layouts.Center, layouts.LogoLarge, layouts.TextSmall
	in.HiddenDetails = []layouts.SenderDetail{layouts.DetailWebsite, layouts.DetailPhone}
	in.HiddenFacts = []layouts.Fact{layouts.FactReference}
	in.HidePaymentText = true
	l, err := layouts.New(tenantID, in, now)
	require.NoError(t, err)
	plain, err := layouts.New(tenantID, layouts.Presets()[0], now)
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, l))
		require.NoError(t, repo.Create(ctx, plain))

		got, err := repo.Get(ctx, l.ID)
		require.NoError(t, err)
		assert.Equal(t, layouts.Center, got.LogoSide)
		assert.Equal(t, layouts.LogoLarge, got.LogoSize)
		assert.Equal(t, layouts.TextSmall, got.TextSize)
		assert.Equal(t, []layouts.SenderDetail{layouts.DetailPhone, layouts.DetailWebsite}, got.HiddenDetails)
		assert.Equal(t, []layouts.Fact{layouts.FactReference}, got.HiddenFacts)
		assert.True(t, got.HidePaymentText)

		in.HiddenDetails, in.HiddenFacts, in.HidePaymentText, in.LogoSize = nil, nil, false, layouts.LogoSmall
		require.NoError(t, got.Revise(in, now))
		require.NoError(t, repo.Update(ctx, got))
		again, err := repo.Get(ctx, l.ID)
		require.NoError(t, err)
		assert.Empty(t, again.HiddenDetails)
		assert.Empty(t, again.HiddenFacts)
		assert.False(t, again.HidePaymentText)
		assert.Equal(t, layouts.LogoSmall, again.LogoSize)

		other, err := repo.Get(ctx, plain.ID)
		require.NoError(t, err)
		assert.Equal(t, layouts.LogoMedium, other.LogoSize)
		assert.True(t, other.ShowsDetail(layouts.DetailIBAN))
		return nil
	}))
}
