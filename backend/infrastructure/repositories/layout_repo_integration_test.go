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
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewLayoutRepo(db)
	tenantA, ctxA := newTestTenant()
	tenantB, ctxB := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	presets := layouts.Presets()
	invoice, err := layouts.New(tenantA, layouts.KindInvoice, "Main", presets[0], now)
	require.NoError(t, err)
	invoice.IsDefault = true
	withLogo := presets[1]
	withLogo.Logo = &layouts.Logo{ContentType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}
	quote, err := layouts.New(tenantA, layouts.KindQuote, "Main", withLogo, now)
	require.NoError(t, err)
	quote.IsDefault = true
	plain, err := layouts.New(tenantA, layouts.KindInvoice, "Plain", presets[2], now)
	require.NoError(t, err)
	other, err := layouts.New(tenantB, layouts.KindOrder, "Main", presets[2], now)
	require.NoError(t, err)
	inA := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctxA, db, fn)) }

	inA(func(ctx context.Context) error {
		require.NoError(t, repo.Create(ctx, invoice))
		require.NoError(t, repo.Create(ctx, plain))
		return repo.Create(ctx, quote)
	})
	require.NoError(t, tenant.WithTenant(ctxB, db, func(ctx context.Context) error { return repo.Create(ctx, other) }))

	inA(func(ctx context.Context) error {
		list, err := repo.List(ctx)
		require.NoError(t, err)
		require.Len(t, list, 3, "the other shop's layout is invisible")
		assert.Equal(t, []string{quote.ID, invoice.ID, plain.ID}, []string{list[0].ID, list[1].ID, list[2].ID}, "by kind, then name")
		assert.True(t, list[1].IsDefault)
		assert.False(t, list[2].IsDefault)

		got, err := repo.Get(ctx, quote.ID)
		require.NoError(t, err)
		assert.Equal(t, withLogo.Logo, got.Logo)
		assert.Equal(t, "#0f766e", got.AccentColor)
		assert.Equal(t, "Main", got.Name)
		_, err = repo.Get(ctx, other.ID)
		assert.ErrorIs(t, err, layouts.ErrNotFound, "the other shop's layout is not this shop's")

		require.NoError(t, quote.Revise(presets[2], now.Add(time.Minute)))
		require.NoError(t, quote.Rename("Short", now.Add(time.Minute)))
		require.NoError(t, repo.Update(ctx, quote))
		got, err = repo.Get(ctx, quote.ID)
		require.NoError(t, err)
		assert.Nil(t, got.Logo)
		assert.Equal(t, layouts.StyleCompact, got.Style)
		assert.Equal(t, "Short", got.Name)

		require.NoError(t, repo.MakeDefault(ctx, plain.ID))
		list, err = repo.List(ctx)
		require.NoError(t, err)
		assert.False(t, list[1].IsDefault, "the invoices' old default is not any more")
		assert.True(t, list[2].IsDefault)
		assert.True(t, list[0].IsDefault, "another kind's default stays")
		assert.ErrorIs(t, repo.MakeDefault(ctx, other.ID), layouts.ErrNotFound)

		require.NoError(t, repo.Delete(ctx, quote.ID))
		assert.ErrorIs(t, repo.Delete(ctx, quote.ID), layouts.ErrNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, other.ID), layouts.ErrNotFound)
		return nil
	})
}

// Names are unique per kind, not across kinds.
func TestLayoutRepo_Integration_namesPerKind(t *testing.T) {
	t.Parallel()
	_, dsn := newIntegrationDBAndDSN(t)
	db := newAppRoleDB(t, dsn)
	repo := repositories.NewLayoutRepo(db)
	tenantID, ctx := newTestTenant()
	now := time.Now().UTC().Truncate(time.Microsecond)
	first, err := layouts.New(tenantID, layouts.KindOrder, "Main", layouts.Presets()[0], now)
	require.NoError(t, err)
	same, err := layouts.New(tenantID, layouts.KindOrder, "MAIN", layouts.Presets()[1], now)
	require.NoError(t, err)
	quote, err := layouts.New(tenantID, layouts.KindQuote, "Main", layouts.Presets()[1], now)
	require.NoError(t, err)

	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, first) }))
	err = tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, same) })
	assert.ErrorIs(t, err, layouts.ErrNameTaken)
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error { return repo.Create(ctx, quote) }))
}

func TestLayoutRepo_Integration_printOptions(t *testing.T) {
	t.Parallel()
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
	l, err := layouts.New(tenantID, layouts.KindInvoice, "Main", in, now)
	require.NoError(t, err)
	plain, err := layouts.New(tenantID, layouts.KindQuote, "Main", layouts.Presets()[0], now)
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
		assert.True(t, got.ShowPaymentQR)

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
