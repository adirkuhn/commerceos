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
	invoice, err := layouts.New(tenantA, layouts.KindInvoice, presets[0], now)
	require.NoError(t, err)
	withLogo := presets[1]
	withLogo.Logo = &layouts.Logo{ContentType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}
	quote, err := layouts.New(tenantA, layouts.KindQuote, withLogo, now)
	require.NoError(t, err)
	other, err := layouts.New(tenantB, layouts.KindOrder, presets[2], now)
	require.NoError(t, err)
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	inA(func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, invoice))
		return repo.Create(ctx, quote)
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return repo.Create(ctx, other) }))

	inA(func(ctx context.Context) error {
		list, err := repo.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 2, "the other shop's layout is invisible")
		assert.Equal(t, quote.ID, list[0].ID, "in the order of the kinds")
		assert.Equal(t, layouts.KindInvoice, list[1].Kind)

		got, err := repo.ByKind(ctx, layouts.KindQuote)
		require.NoError(t, err)
		assert.Equal(t, withLogo.Logo, got.Logo)
		assert.Equal(t, "#0f766e", got.AccentColor)
		_, err = repo.ByKind(ctx, layouts.KindOrder)
		assert.ErrorIs(t, err, layouts.ErrNotFound, "the other shop's orders layout is not this shop's")

		in := presets[2]
		require.NoError(t, quote.Revise(in, now.Add(time.Minute)))
		require.NoError(t, repo.Update(ctx, quote))
		got, err = repo.ByKind(ctx, layouts.KindQuote)
		require.NoError(t, err)
		assert.Nil(t, got.Logo)
		assert.Equal(t, layouts.StyleCompact, got.Style)
		assert.Equal(t, layouts.KindQuote, got.Kind)

		require.NoError(t, repo.Delete(ctx, layouts.KindQuote))
		assert.ErrorIs(t, repo.Delete(ctx, layouts.KindQuote), layouts.ErrNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, layouts.KindOrder), layouts.ErrNotFound)
		return nil
	})
}

// A shop has at most one layout per kind.
func TestLayoutRepo_Integration_onePerKind(t *testing.T) {
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewLayoutRepo(db)
	tenantID, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	first, err := layouts.New(tenantID, layouts.KindOrder, layouts.Presets()[0], now)
	require.NoError(t, err)
	second, err := layouts.New(tenantID, layouts.KindOrder, layouts.Presets()[1], now)
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, first) }))
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, second) })
	assert.Error(t, err)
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
	in.ShowPaymentQR = true
	l, err := layouts.New(tenantID, layouts.KindInvoice, in, now)
	require.NoError(t, err)
	plain, err := layouts.New(tenantID, layouts.KindQuote, layouts.Presets()[0], now)
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, l))
		require.NoError(t, repo.Create(ctx, plain))

		got, err := repo.ByKind(ctx, layouts.KindInvoice)
		require.NoError(t, err)
		assert.Equal(t, layouts.Center, got.LogoSide)
		assert.Equal(t, layouts.LogoLarge, got.LogoSize)
		assert.Equal(t, layouts.TextSmall, got.TextSize)
		assert.Equal(t, []layouts.SenderDetail{layouts.DetailPhone, layouts.DetailWebsite}, got.HiddenDetails)
		assert.Equal(t, []layouts.Fact{layouts.FactReference}, got.HiddenFacts)
		assert.True(t, got.HidePaymentText)
		assert.True(t, got.ShowPaymentQR)

		in.HiddenDetails, in.HiddenFacts, in.HidePaymentText, in.LogoSize = nil, nil, false, layouts.LogoSmall
		require.NoError(t, got.Revise(in, now))
		require.NoError(t, repo.Update(ctx, got))
		again, err := repo.ByKind(ctx, layouts.KindInvoice)
		require.NoError(t, err)
		assert.Empty(t, again.HiddenDetails)
		assert.Empty(t, again.HiddenFacts)
		assert.False(t, again.HidePaymentText)
		assert.Equal(t, layouts.LogoSmall, again.LogoSize)

		other, err := repo.ByKind(ctx, layouts.KindQuote)
		require.NoError(t, err)
		assert.Equal(t, layouts.LogoMedium, other.LogoSize)
		assert.True(t, other.ShowsDetail(layouts.DetailIBAN))
		return nil
	}))
}
